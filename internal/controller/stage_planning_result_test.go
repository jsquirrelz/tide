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
	failure := errors.New("read failed")
	for _, tc := range []struct {
		name  string
		work  error
		after time.Duration
		err   error
	}{
		// Every Stage and Task of a Project contends for one Lease when a Job
		// finishes; losing that race must not cost a full polling interval.
		{"lease contention", stageadmission.ErrAdmissionLeaseBusy, time.Second, nil},
		{"wrapped lease contention", fmt.Errorf("prepare: %w", stageadmission.ErrAdmissionLeaseBusy), time.Second, nil},
		{"planning hold", errStagePlanningHeld, 30 * time.Second, nil},
		{"recorded", nil, 30 * time.Second, nil},
		{"failure", failure, 30 * time.Second, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := stagePlannerIntentResult(tc.work)
			if result.RequeueAfter != tc.after || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
				t.Fatalf("got %v, %v; want %v, %v", result.RequeueAfter, err, tc.after, tc.err)
			}
		})
	}
}

func TestStageOutcomeIntentResultRetriesContentionPromptly(t *testing.T) {
	hold := errors.New("capacity held")
	joined := errors.Join(stageadmission.ErrAdmissionLeaseBusy, errors.New("release failed"))
	for _, tc := range []struct {
		name  string
		work  error
		after time.Duration
		err   error
	}{
		{"lease contention", stageadmission.ErrAdmissionLeaseBusy, time.Second, nil},
		{"recorded", nil, 30 * time.Second, nil},
		{"hold", hold, 30 * time.Second, nil},
		// A contended Lease joined with an independent failure is still a failure.
		{"joined failure", joined, 0, joined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := stageOutcomeIntentResult(tc.work)
			if result.RequeueAfter != tc.after || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
				t.Fatalf("got %v, %v; want %v, %v", result.RequeueAfter, err, tc.after, tc.err)
			}
		})
	}
}
