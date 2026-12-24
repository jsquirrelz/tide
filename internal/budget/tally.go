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

// Package budget — see doc.go for package overview.
package budget

import (
	"context"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// MaybeResetWindow checks if the rolling window has elapsed since WindowStart
// and zeros the tally + advances WindowStart if so. Idempotent: returns
// false (no-op) when window hasn't elapsed, when RollingWindowCapCents is
// unconfigured (zero or negative), or when WindowStart is nil.
//
// Called by ProjectReconciler at the start of each budget-gate evaluation so
// the cap reflects current-window spend. Re-read the window on each optimistic
// retry: another reset may already have advanced it and accumulated new usage.
// A delayed reset must not erase that usage or move the new window's start.
//
// Window duration defaults to 24h when Spec.Budget.RollingWindowDuration is nil
// (Phase 04.1 P4.1 per locked user decision 1).
//
// Returns (true, nil) when the window was reset. Returns (false, nil) when the
// window has not elapsed or no rolling cap is configured. Returns (false, err)
// on read or Status patch failure. The caller's budget is refreshed only after
// a successful read/no-op or confirmed write; an uncertain write leaves it
// unchanged and must stop the caller's gate evaluation until retry.
//
// Phase 04.1 P4.1.
func MaybeResetWindow(ctx context.Context, c client.Client, project *tidev1alpha3.Project, now time.Time) (bool, error) {
	if project == nil {
		return false, nil
	}
	reset := false
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		latest := &tidev1alpha3.Project{}
		if err := c.Get(ctx, client.ObjectKeyFromObject(project), latest); err != nil {
			return err
		}
		if latest.UID != project.UID {
			return fmt.Errorf("project identity changed")
		}
		windowDur := 24 * time.Hour
		if latest.Spec.Budget.RollingWindowDuration != nil {
			windowDur = latest.Spec.Budget.RollingWindowDuration.Duration
		}
		if latest.Spec.Budget.RollingWindowCapCents <= 0 || latest.Status.Budget.WindowStart == nil ||
			now.Sub(latest.Status.Budget.WindowStart.Time) < windowDur {
			project.Status.Budget = latest.Status.Budget
			return nil
		}

		patch := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
		latest.Status.Budget.CostSpentCents = 0
		latest.Status.Budget.TokensSpent = 0
		// The bypass baseline belongs to the expired window (CR-01 / Phase 27).
		latest.Status.Budget.BypassBaselineCents = 0
		// UnknownCostDispatches is a cumulative diagnostic, not proof that an
		// unknown charge became known when its budget window expired. Preserve
		// it and all completion markers across the reset.
		nowMeta := metav1.NewTime(now)
		latest.Status.Budget.WindowStart = &nowMeta
		if err := c.Status().Patch(ctx, latest, patch); err != nil {
			return err
		}
		project.Status.Budget = latest.Status.Budget
		reset = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("budget: window reset: %w", err)
	}
	return reset, nil
}
