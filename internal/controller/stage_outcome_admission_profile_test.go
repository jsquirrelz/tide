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
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Opt-in diagnostic over the same native fixture/real clock as the unchanged
// acceptance regression. It reports completed phases even when dispatch fails.
func TestStageOutcomeAdmissionProfile(t *testing.T) {
	t.Parallel()
	if os.Getenv("TIDE_OUTCOME_ADMISSION_PROFILE") != "1" {
		t.Skip("opt-in admission phase diagnostic")
	}
	start := time.Now()
	r, _, scope, _ := configuredSyntheticOutcomeDispatch(t)
	restored := time.Now()
	type phase struct {
		Operation string
		Status    string
		Start     time.Time
		End       time.Time
		Seconds   float64
	}
	var mu sync.Mutex
	var phases []phase
	ctx := stageadmission.WithAdmissionTiming(context.Background(), func(e stageadmission.AdmissionTiming) {
		end := time.Now()
		mu.Lock()
		defer mu.Unlock()
		phases = append(phases, phase{e.Operation, e.Status, end.Add(-time.Duration(e.Seconds * float64(time.Second))), end, e.Seconds})
	})
	defer func() {
		var current tidev1.Stage
		readErr := r.Get(context.Background(), client.ObjectKeyFromObject(scope), &current)
		var requested *time.Time
		if readErr == nil && current.Status.VerificationExecution != nil {
			v := current.Status.VerificationExecution.RequestedAt.Time
			requested = &v
		}
		mu.Lock()
		defer mu.Unlock()
		result := struct {
			FixtureStart    time.Time
			FixtureRestored time.Time
			RequestedAt     *time.Time
			End             time.Time
			Phases          []phase
		}{start, restored, requested, time.Now(), phases}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Error(err)
			return
		}
		t.Log("ADMISSION_PROFILE " + string(raw))
	}()
	bound, job, err := r.dispatchStageOutcome(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if bound == nil || job == nil || bound.Status.VerificationExecution == nil || bound.Status.VerificationExecution.DispatchStartedAt == nil {
		t.Fatal("native admission did not activate original work")
	}
}
