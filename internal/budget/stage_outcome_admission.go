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
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// StageOutcomeReservationAdmission protects the independent Stage verifier
// through the shared Project accounting and one-shot bypass slot. Check must
// prove the original Project Lease, current retained input and child seal,
// applicable policies, gates and worker capacity. Outcome costs are outside
// executor envelopes. Financial admission alone never authorizes a Job.
type StageOutcomeReservationAdmission StageReservationAdmission

func (a StageOutcomeReservationAdmission) admission() StageReservationAdmission {
	shared := StageReservationAdmission(a)
	shared.lane = "verifier"
	return shared
}

func (a StageOutcomeReservationAdmission) Reserve(ctx context.Context, expected *tidev1.Stage, cents int64) (*tidev1.Stage, error) {
	return a.admission().Reserve(ctx, expected, cents)
}

func (a StageOutcomeReservationAdmission) CheckReservedHeadroom(ctx context.Context, expected *tidev1.Stage, project *tidev1.Project) error {
	return a.admission().CheckReservedHeadroom(ctx, expected, project)
}

func (a StageOutcomeReservationAdmission) ClaimBypass(ctx context.Context, expected *tidev1.Stage) (*tidev1.Project, error) {
	return a.admission().ClaimBypass(ctx, expected)
}

// IsStageOutcomeBudgetBypassed retains consumed authority only for its own
// active reserved outcome attempt; another Stage role cannot inherit it.
func IsStageOutcomeBudgetBypassed(project *tidev1.Project, scope *tidev1.Stage, now time.Time) bool {
	return isStageLaneBudgetBypassed(project, scope, now, "verifier")
}

// ReleaseStageOutcomeBypassClaim retires the independently settled outcome's
// grant. The caller must retain its immutable settlement archive, prove stopped
// work and hold the original Project cleanup Lease. New grants remain intact.
func ReleaseStageOutcomeBypassClaim(ctx context.Context, reader client.Reader, writer client.Writer, expected *tidev1.Stage) error {
	return releaseStageLaneBypassClaim(ctx, reader, writer, expected, "verifier")
}
