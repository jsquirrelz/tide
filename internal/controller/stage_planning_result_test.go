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

package controller

import (
	"errors"
	"fmt"
	"testing"
	"time"

	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

func TestStagePlannerIntentResultRetriesContentionPromptly(t *testing.T) {
	t.Parallel()
	failure := errors.New("read failed")
	for _, tc := range []struct {
		name   string
		work   error
		after  time.Duration
		err    error
		reason string
	}{
		// Every Stage and Task of a Project contends for one Lease when a Job
		// finishes; losing that race must not cost a full polling interval.
		{"lease contention", stageadmission.ErrAdmissionLeaseBusy, time.Second, nil, ""},
		{"wrapped lease contention", fmt.Errorf("prepare: %w", stageadmission.ErrAdmissionLeaseBusy), time.Second, nil, ""},
		{"planning hold", errStagePlanningHeld, 30 * time.Second, nil, "PlanningHeld"},
		{"planning hold with a detail cause", fmt.Errorf("%w: %w", errStagePlanningHeld, failure), 30 * time.Second, nil, "PlanningHeld"},
		{"capability", fmt.Errorf("%w: %w: missing Stage planning strategy", errStagePlanningHeld, errStageCapabilityUnavailable), 30 * time.Second, nil, "CapabilityUnavailable"},
		{"recorded", nil, 30 * time.Second, nil, ""},
		// A failure requeues through the error backoff alone; controller-runtime ignores a result beside it.
		{"failure", failure, 0, failure, ""},
		{"contention joined with a failure", errors.Join(stageadmission.ErrAdmissionLeaseBusy, failure), 0, failure, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, work := stagePlannerIntentResult(tc.work)
			if waiting, ok := waitingFor(work); tc.reason != "" && (!ok || waiting.Reason != tc.reason) {
				t.Fatalf("published %+v for %v", waiting, work)
			}
			result, err := reconcileExit(result, work)
			if result.RequeueAfter != tc.after || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
				t.Fatalf("got %v, %v; want %v, %v", result.RequeueAfter, err, tc.after, tc.err)
			}
		})
	}
}

func TestStageOutcomeIntentResultRetriesContentionPromptly(t *testing.T) {
	t.Parallel()
	hold := errors.New("capacity held")
	joined := errors.Join(stageadmission.ErrAdmissionLeaseBusy, errors.New("release failed"))
	for _, tc := range []struct {
		name   string
		work   error
		after  time.Duration
		err    error
		reason string
	}{
		{"lease contention", stageadmission.ErrAdmissionLeaseBusy, time.Second, nil, ""},
		{"recorded", nil, 30 * time.Second, nil, ""},
		{"recorded hold", hold, 30 * time.Second, nil, ""},
		{"acceptance pending", fmt.Errorf("child: %w", stageadmission.ErrStageAcceptanceMissing), 30 * time.Second, nil, "StageAcceptanceMissing"},
		// A contended Lease joined with an independent failure is still a failure.
		{"joined failure", joined, 0, joined, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, work := stageOutcomeIntentResult(tc.work)
			if waiting, ok := waitingFor(work); tc.reason != "" && (!ok || waiting.Reason != tc.reason) {
				t.Fatalf("published %+v for %v", waiting, work)
			}
			result, err := reconcileExit(result, work)
			if result.RequeueAfter != tc.after || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
				t.Fatalf("got %v, %v; want %v, %v", result.RequeueAfter, err, tc.after, tc.err)
			}
		})
	}
}
