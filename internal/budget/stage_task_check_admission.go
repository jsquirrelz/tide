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

package budget

import (
	"context"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// StageTaskCheckReservationAdmission protects independent check work using
// the same Project accounting and bypass slot as planner/executor admissions.
// Check owns the original Project Lease, current check inputs and all gates.
type StageTaskCheckReservationAdmission StageTaskReservationAdmission

func (a StageTaskCheckReservationAdmission) admission() StageTaskReservationAdmission {
	shared := StageTaskReservationAdmission(a)
	shared.lane = "verifier"
	return shared
}

func (a StageTaskCheckReservationAdmission) Reserve(ctx context.Context, expected *tidev1.Task, cents int64) (*tidev1.Task, error) {
	return a.admission().Reserve(ctx, expected, cents)
}

func (a StageTaskCheckReservationAdmission) CheckProjectHeadroom(ctx context.Context, expected *tidev1.Task, project *tidev1.Project, estimate int64) error {
	return a.admission().CheckProjectHeadroom(ctx, expected, project, estimate)
}

func (a StageTaskCheckReservationAdmission) ClaimBypass(ctx context.Context, expected *tidev1.Task) (*tidev1.Project, error) {
	return a.admission().ClaimBypass(ctx, expected)
}

// IsStageTaskCheckBudgetBypassed never inherits another attempt's consumed grant.
func IsStageTaskCheckBudgetBypassed(project *tidev1.Project, scope *tidev1.Task, now time.Time) bool {
	return isStageTaskLaneBudgetBypassed(project, scope, now, "verifier")
}
