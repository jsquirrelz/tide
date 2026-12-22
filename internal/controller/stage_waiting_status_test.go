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
	"fmt"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestWaitingConditionNamesLastingOutcomes(t *testing.T) {
	ctx := context.Background()
	base := fake.NewClientBuilder().WithScheme(fakeSchemeWithAll(t)).Build()
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "waiting"}}
	c := fake.NewClientBuilder().WithScheme(base.Scheme()).WithStatusSubresource(scope).WithObjects(scope).Build()
	key := client.ObjectKeyFromObject(scope)
	read := func() (*metav1.Condition, string) {
		t.Helper()
		var current tidev1.Stage
		if err := c.Get(ctx, key, &current); err != nil {
			t.Fatal(err)
		}
		return meta.FindStatusCondition(current.Status.Conditions, stageWaitingCondition), current.ResourceVersion
	}
	// Each observation reads the Stage as a reconcile would before publishing.
	observeKey := func(key client.ObjectKey, err error) {
		t.Helper()
		ctx, seen := observeWaiting(ctx)
		var current tidev1.Stage
		if err := c.Get(ctx, key, &current); err != nil {
			t.Fatal(err)
		}
		noteWaiting(ctx, current.Status.Conditions)
		publishStageWaiting(ctx, c, key, err, seen)
	}
	observe := func(err error) {
		t.Helper()
		observeKey(key, err)
	}

	held := fmt.Errorf("%w: Project has VerifyHalt", stageadmission.ErrExecutionHeld)
	observe(held)
	cond, version := read()
	if cond == nil || cond.Status != metav1.ConditionTrue || cond.Reason != "ExecutionHeld" || cond.Message != held.Error() {
		t.Fatalf("lasting hold not published: %+v", cond)
	}
	observe(held)
	if _, again := read(); again != version {
		t.Fatal("an unchanged hold rewrote status")
	}
	for _, transient := range []error{stageadmission.ErrAdmissionLeaseBusy, errors.New("status write failed"), errors.Join(held, errors.New("cleanup failed"))} {
		observe(transient)
		if now, again := read(); again != version || now.Reason != "ExecutionHeld" {
			t.Fatalf("%v replaced the lasting hold: %+v", transient, now)
		}
	}
	observe(fmt.Errorf("dispatch: %w", podjob.ErrExecutorCapacityFull))
	if cond, _ = read(); cond.Reason != "ExecutorCapacityFull" || cond.Status != metav1.ConditionTrue {
		t.Fatalf("changed hold not published: %+v", cond)
	}
	parked := fmt.Errorf("%w: original attempt bound reached", errStageTaskCheckWindowExhausted)
	observe(parked)
	if cond, _ = read(); cond.Reason != "TaskIntegrationRecheckExhausted" || cond.Status != metav1.ConditionTrue {
		t.Fatalf("parked hold not published: %+v", cond)
	}
	observe(nil)
	cond, version = read()
	if cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != stageWaitingCleared {
		t.Fatalf("progress did not clear the hold: %+v", cond)
	}
	observe(nil)
	if _, again := read(); again != version {
		t.Fatal("unchanged progress rewrote status")
	}

	// An object that never waited gains no condition.
	quiet := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "quiet"}}
	if err := c.Create(ctx, quiet); err != nil {
		t.Fatal(err)
	}
	observeKey(client.ObjectKeyFromObject(quiet), nil)
	if err := c.Get(ctx, client.ObjectKeyFromObject(quiet), quiet); err != nil || len(quiet.Status.Conditions) != 0 {
		t.Fatalf("progress wrote a condition on a quiet Stage: %v %+v", err, quiet.Status.Conditions)
	}
}
