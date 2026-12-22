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
	"errors"
	"math"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestStageTaskCheckOriginalWindowBounds(t *testing.T) {
	t.Parallel()
	started := time.Unix(1000, 0).UTC()
	for _, tc := range []struct {
		name          string
		elapsed       time.Duration
		attempts      int32
		cents         int64
		wantExhausted bool
	}{
		{name: "cumulative equality", attempts: 1, cents: 987},
		{name: "cumulative excess", attempts: 1, cents: 988, wantExhausted: true},
		{name: "third total attempt", attempts: 2, cents: 1},
		{name: "fourth total attempt", attempts: 3, cents: 1, wantExhausted: true},
		{name: "fits complete Job grace", elapsed: 20*time.Minute - 61*time.Second, attempts: 1, cents: 1},
		{name: "expired original clock", elapsed: 20 * time.Minute, attempts: 1, cents: 1, wantExhausted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := stageTaskCheckWindow{started: started, deadline: started.Add(20 * time.Minute), budget: new(int64(1000)), settled: 13, maximum: 3, attempts: tc.attempts}
			caps := dispatch.Caps{WallClockSeconds: 1}
			err := window.checkAdmission(started.Add(tc.elapsed), caps, tc.cents, true)
			if errors.Is(err, errStageTaskCheckWindowExhausted) != tc.wantExhausted || !tc.wantExhausted && err != nil {
				t.Fatalf("original window admission: %v", err)
			}
		})
	}
	t.Run("original requested time pins reduced cap", func(t *testing.T) {
		window := stageTaskCheckWindow{started: started, deadline: started.Add(20 * time.Minute)}
		requested := started.Add(10 * time.Minute)
		caps, err := window.runtimeCaps(dispatch.Caps{WallClockSeconds: 900}, requested)
		if err != nil || caps.WallClockSeconds != 390 {
			t.Fatalf("recheck cap and grace do not fit original window: %+v %v", caps, err)
		}
		// Waiting for activation cannot change immutable input. It can exhaust
		// admission for that input, without renewing either deadline or cap.
		window.maximum, window.attempts = 3, 2
		if err := window.checkAdmission(requested, caps, 1, false); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(window.checkAdmission(requested.Add(151*time.Second), caps, 1, false), errStageTaskCheckWindowExhausted) {
			t.Fatal("waiting renewed the Job runtime window")
		}
	})
	t.Run("overflow and backwards clock remain authority errors", func(t *testing.T) {
		window := stageTaskCheckWindow{started: started, deadline: started.Add(time.Hour), settled: math.MaxInt64, maximum: 3, attempts: 1}
		for _, err := range []error{window.checkAdmission(started, dispatch.Caps{WallClockSeconds: 1}, 1, true), window.checkAdmission(started.Add(-time.Second), dispatch.Caps{WallClockSeconds: 1}, 0, true)} {
			if err == nil || errors.Is(err, errStageTaskCheckWindowExhausted) {
				t.Fatalf("invalid authority hidden as ordinary exhaustion: %v", err)
			}
		}
	})
}

// The worker cap is derived from the original request, never an observation clock.
func TestStageTaskCheckTwelveMinuteCaps(t *testing.T) {
	t.Parallel()
	start := time.Unix(1000, 0).UTC()
	window := stageTaskCheckWindow{started: start, deadline: start.Add(720 * time.Second)}
	for _, tc := range []struct {
		elapsed time.Duration
		want    int
	}{{0, 480}, {120 * time.Second, 390}, {240 * time.Second, 300}} {
		request := start.Add(tc.elapsed)
		caps, err := window.runtimeCaps(dispatch.Caps{WallClockSeconds: 900}, request)
		if err != nil || caps.WallClockSeconds != tc.want {
			t.Fatalf("elapsed %s: cap=%d error=%v", tc.elapsed, caps.WallClockSeconds, err)
		}
		again, err := window.runtimeCaps(dispatch.Caps{WallClockSeconds: 900}, request)
		if err != nil || again != caps {
			t.Fatal("original requested-time cap changed", err)
		}
	}
}

// Repair planners and Task executors fit the same retained loop window: the
// lesser of the role default and the remainder at the pinned instant, less Job
// grace and activation headroom. A window without room parks; it never renews.
func TestStageRepairWindowWorkerCaps(t *testing.T) {
	t.Parallel()
	start := time.Unix(1000, 0).UTC()
	deadline := start.Add(12 * time.Minute)
	for _, tc := range []struct {
		name     string
		elapsed  time.Duration
		def      int64
		want     int64
		wantPark bool
	}{
		{name: "executor default exceeds twelve-minute window", def: 1200, want: 480},
		{name: "slow planning round leaves less", elapsed: 6 * time.Minute, def: 1200, want: 210},
		{name: "authored cap below remainder is kept", def: 300, want: 300},
		{name: "check default exceeds twelve-minute window", def: 900, want: 480},
		{name: "check after slow executor fits loop remainder", elapsed: 6 * time.Minute, def: 900, want: 210},
		{name: "remainder holds only grace and activation", elapsed: 12*time.Minute - 80*time.Second, def: 1200, wantPark: true},
		{name: "expired window", elapsed: 13 * time.Minute, def: 1200, wantPark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := stageRepairWindowWorker(deadline, start.Add(tc.elapsed), tc.def, "Task executor")
			outcome, parked := stageadmission.OutcomeOf(err)
			if tc.wantPark {
				if !parked || outcome.Reason != "VerificationLoopExhausted" {
					t.Fatalf("worker=%d error=%v, want VerificationLoopExhausted park", got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("worker=%d error=%v, want %d", got, err, tc.want)
			}
		})
	}
}

// A revision an operator supplied through rescope carries the operator's source
// and no planner execution: it is not a repair, so its Task members keep their
// caps. Only a plan a repair planner authored joins the original window.
func TestStageRepairTaskWindowCapsKeepSuppliedRevisionCaps(t *testing.T) {
	t.Parallel()
	parent := &tidev1.Stage{
		ObjectMeta: metav1.ObjectMeta{Name: "left", Namespace: "tide", UID: types.UID("left-uid")},
		Spec:       tidev1.StageSpec{Plan: &tidev1.StagePlanBinding{Revision: 2, Artifact: tidev1.StageArtifactRef{SourceUID: "operator-source"}}},
	}
	task := &tidev1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "first", Namespace: "tide"},
		Spec:       tidev1.TaskSpec{StageRef: &tidev1.TaskStageRef{Name: "left", UID: "left-uid", Revision: 2}},
	}
	r := &TaskReconciler{Deps: TaskReconcilerDeps{CompletionReader: fake.NewClientBuilder().WithScheme(ancestryScheme(t)).WithObjects(parent).Build()}}
	caps := dispatch.Caps{WallClockSeconds: 1200}
	for _, role := range []string{"Task executor", "Task check"} {
		got, err := r.stageRepairTaskWindowCaps(context.Background(), nil, task, caps, time.Unix(1000, 0), role)
		if err != nil || got != caps {
			t.Fatalf("%s caps=%+v error=%v, want unchanged %+v", role, got, err, caps)
		}
	}
}
