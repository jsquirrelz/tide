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
