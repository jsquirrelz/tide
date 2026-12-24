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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestOutcomeOfReachesOnlyLoneOutcomes(t *testing.T) {
	t.Parallel()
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
		{"native reference race", fmt.Errorf("observe: %w", ErrNativeReferencesChanged), "ObservationChanged", time.Second},
		{"inventory version race", errors.Join(ErrInventoryVersionChanged, nil), "ObservationChanged", time.Second},
		{"race joined with a failure", errors.Join(ErrNativeReferencesChanged, failure), "", 0},
		{"joined with a failure", errors.Join(wait, failure), "", 0},
		{"failure", failure, "", 0},
		{"lookalike text", errors.New(wait.Error()), "", 0},
		// An absent acceptance receipt is pending for a dependent and a failure elsewhere.
		{"acceptance receipt", ErrTaskAcceptanceMissing, "", 0},
		{"success", nil, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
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
	t.Parallel()
	cause := errors.New("inference endpoint capacity exhausted; dispatch held")
	err := Wait("EndpointCapacityExhausted", 10*time.Second, cause)
	if err.Error() != cause.Error() || !errors.Is(err, cause) {
		t.Fatalf("outcome changed its cause: %v", err)
	}
	if ErrAdmissionLeaseBusy.Error() != "project admission lease is held by another worker" || ErrExecutionHeld.Error() != "ExecutionHeld" || ErrNativeReferencesChanged.Error() != "native retained references changed during observation" || ErrInventoryVersionChanged.Error() != "project version changed during inventory read" {
		t.Fatal("sentinel text changed")
	}
}

// requireObservationRace fails unless err is a lone optimistic read race
// exactly when race is set. A failure that only resembles one stays a failure.
func requireObservationRace(t *testing.T, err error, race bool) {
	t.Helper()
	o, ok := OutcomeOf(err)
	if ok != race || ok && (o.Reason != "ObservationChanged" || o.After != time.Second) {
		t.Fatalf("observation race %t for %v, want %t", ok, err, race)
	}
}

func TestFenceVersionSeparatesRacesFromFailures(t *testing.T) {
	t.Parallel()
	observed := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{UID: "stage-uid", ResourceVersion: "1"}}
	deleting := metav1.Now()
	for _, tc := range []struct {
		name       string
		change     func(*tidev1.Stage)
		consistent bool
		fails      bool
		race       bool
	}{
		{"unchanged", func(*tidev1.Stage) {}, true, false, false},
		{"new version", func(s *tidev1.Stage) { s.ResourceVersion = "2" }, true, true, true},
		{"new version with changed status", func(s *tidev1.Stage) { s.ResourceVersion = "2" }, false, true, true},
		{"replaced", func(s *tidev1.Stage) { s.UID, s.ResourceVersion = "replacement", "2" }, true, true, false},
		{"deletion began", func(s *tidev1.Stage) { s.ResourceVersion, s.DeletionTimestamp = "2", &deleting }, true, true, false},
		{"inconsistent at the same version", func(*tidev1.Stage) {}, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fresh := observed.DeepCopy()
			tc.change(fresh)
			err := FenceVersion("stage changed during fixture", observed, fresh, tc.consistent)
			if (err != nil) != tc.fails || tc.fails && err.Error() != "stage changed during fixture" {
				t.Fatalf("got %v", err)
			}
			if tc.fails {
				requireObservationRace(t, err, tc.race)
				if errors.Is(err, ErrObservationChanged) != tc.race {
					t.Fatalf("sentinel match %t for %v", !tc.race, err)
				}
			}
		})
	}
}
