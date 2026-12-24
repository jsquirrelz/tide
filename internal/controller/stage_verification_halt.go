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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var errVerificationHalt = errors.New("project verification halt")
var errProjectVerificationHeld = stageadmission.Wait("VerificationHalted", 30*time.Second, fmt.Errorf("%w: %w", errStagePlanningHeld, errVerificationHalt))

// All planner, executor and verifier work enters here. Terminal recovery
// still uses AcquireForCleanup, including while the halt write is failing.
// site names the caller in the Lease holder identity and contention metric.
func acquireStageWork(ctx context.Context, site string, reader client.Reader, writer client.Client, project *tidev1.Project) (*stageadmission.AdmissionLease, error) {
	// A published halt holds until an exact operator resume, which itself
	// needs the Lease. Waiting on it takes none; an unpublished or incomplete
	// halt still takes the Lease-held repair below.
	if meta.IsStatusConditionTrue(project.Status.Conditions, tidev1.ConditionVerifyHalt) && stageadmission.VerificationHaltSettled(ctx, reader, project) {
		return nil, errProjectVerificationHeld
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: reader, Writer: writer, Site: site}).Acquire(ctx, project, string(uuid.NewUUID()))
	if stageadmission.AdmissionContended(project, err) {
		return nil, stageadmission.ErrAdmissionLeaseBusy
	}
	if err != nil {
		return nil, err
	}
	held, err := stageadmission.RepairVerificationHalt(ctx, reader, writer.Status(), lease, project)
	if err == nil && !held {
		return lease, nil
	}
	if err = errors.Join(err, lease.Release(ctx)); err == nil {
		return nil, errProjectVerificationHeld
	}
	if held {
		// Keep failed writes and releases out of normal planning hold handling.
		return nil, errors.Join(errVerificationHalt, err)
	}
	return nil, err
}

func verificationBlocked(conditions []metav1.Condition) bool {
	halt := meta.FindStatusCondition(conditions, tidev1.ConditionVerifyHalt)
	return halt != nil && halt.Reason == stageadmission.VerificationBlocked && halt.Status != metav1.ConditionFalse
}

func blockedVerificationReadiness(conditions []metav1.Condition, ready metav1.Condition) metav1.Condition {
	if halt := meta.FindStatusCondition(conditions, tidev1.ConditionVerifyHalt); halt != nil && halt.Reason == stageadmission.VerificationBlocked && halt.Status != metav1.ConditionFalse {
		ready.Status, ready.Reason, ready.Message = metav1.ConditionFalse, halt.Reason, halt.Message
	}
	return ready
}
