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
	"fmt"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestTaskExecutionHoldsAcrossAncestry(t *testing.T) {
	t.Parallel()
	for _, hold := range []string{tidev1.ConditionBillingHalt, tidev1.ConditionFailureHalt, tidev1.ConditionVerifyHalt, tidev1.ConditionRescopeHold, tidev1.ConditionCulled} {
		for _, level := range []int{-1, 0, 1, 2, 3, 4} {
			t.Run(fmt.Sprintf("%s/level=%d", hold, level), func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				c, task := taskAncestryFixture(t)
				ancestry, err := ReadTaskAncestry(ctx, c, task)
				if err != nil {
					t.Fatal(err)
				}
				var object client.Object
				var conditions *[]metav1.Condition
				switch level {
				case -1:
					object = ancestry.Project
					conditions = &ancestry.Project.Status.Conditions
				case 4:
					object = task
					conditions = &task.Status.Conditions
				default:
					object = ancestry.Stages[level]
					conditions = &ancestry.Stages[level].Status.Conditions
				}
				for _, status := range []metav1.ConditionStatus{metav1.ConditionTrue, metav1.ConditionUnknown, metav1.ConditionFalse} {
					*conditions = []metav1.Condition{{Type: hold, Status: status, ObservedGeneration: 0, Reason: "Fixture", Message: "hold"}}
					if err := c.Update(ctx, object); err != nil {
						t.Fatal(err)
					}
					if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
						t.Fatal(err)
					}
					err := VerifyTaskExecutionHolds(ctx, c, task)
					if (err != nil) != (status != metav1.ConditionFalse) || err != nil && !errors.Is(err, ErrExecutionHeld) {
						t.Fatalf("hold status=%s err=%v", status, err)
					}
				}
			})
		}
	}
}

func TestTaskExecutionHoldsRejectsCallerStatusAndVerificationPhase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c, task := taskAncestryFixture(t)
	task.Status.Conditions = []metav1.Condition{{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue}}
	if err := c.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	forged := task.DeepCopy()
	forged.Status.Conditions = nil
	if err := VerifyTaskExecutionHolds(ctx, c, forged); err == nil {
		t.Fatal("caller status bypassed authoritative hold")
	}
	task.Status.Conditions = nil
	task.Status.Phase = tidev1.LevelPhaseVerifyHalted
	if err := c.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := VerifyTaskExecutionHolds(ctx, c, task); !errors.Is(err, ErrExecutionHeld) {
		t.Fatal("verification phase bypassed hold", err)
	}
}

func TestTaskExecutionHoldsRejectsDeclaredCullBeforeStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []metav1.ConditionStatus{"", metav1.ConditionFalse, metav1.ConditionTrue} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			c, task := taskAncestryFixture(t)
			if err := VerifyTaskExecutionHolds(ctx, c, task); err != nil {
				t.Fatal(err)
			}
			task.Spec.Culled = &tidev1.CullMarker{}
			if status != "" {
				task.Status.Conditions = []metav1.Condition{{Type: tidev1.ConditionCulled, Status: status}}
			}
			if err := c.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := VerifyTaskExecutionHolds(ctx, c, task); !errors.Is(err, ErrExecutionHeld) {
				t.Fatal("declared cull did not stop execution before status propagation", err)
			}
			forged := task.DeepCopy()
			forged.Spec.Culled = nil
			forged.Status.Conditions = nil
			if err := VerifyTaskExecutionHolds(ctx, c, forged); err == nil {
				t.Fatal("caller spec bypassed authoritative cull")
			}
		})
	}
}
