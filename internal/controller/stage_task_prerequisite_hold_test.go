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

	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

func TestStageTaskPrerequisiteHoldPreservesFailures(t *testing.T) {
	readFailure := errors.New("failed authoritative prerequisite read")
	cleanupFailure := errors.New("failed original Job cleanup")
	for _, pending := range []error{stageadmission.ErrStageAcceptanceMissing,
		stageadmission.ErrTaskAcceptanceMissing, stageadmission.ErrStageAcceptancePending,
		stageadmission.ErrTaskAcceptancePending} {
		t.Run(pending.Error(), func(t *testing.T) {
			wrapped := fmt.Errorf("accepted prerequisite identity: %w", pending)
			for _, err := range []error{wrapped, errors.Join(wrapped),
				fmt.Errorf("lease result: %w", errors.Join(errors.Join(wrapped)))} {
				if !stageTaskPrerequisitePending(err) {
					t.Fatal("expected prerequisite wait becomes an error retry", err)
				}
			}
			for _, err := range []error{errors.Join(wrapped, cleanupFailure),
				fmt.Errorf("dispatch recovery: %w", errors.Join(wrapped, readFailure))} {
				if stageTaskPrerequisitePending(err) {
					t.Fatal("prerequisite wait hid a cleanup or authoritative read failure")
				}
			}
		})
	}
	// A clean Project verification halt is a held observation: the condition
	// records it and the Task polls, so a later deletion or resume is not
	// delayed by error backoff. A halt whose write or lease release failed is
	// still an error.
	for _, err := range []error{errProjectVerificationHeld, fmt.Errorf("lease-acquire: %w", errProjectVerificationHeld)} {
		if !stageTaskPrerequisitePending(err) {
			t.Fatal("a clean verification halt became an error retry", err)
		}
	}
	for _, err := range []error{errors.Join(errVerificationHalt, readFailure), errVerificationHalt,
		errors.Join(errProjectVerificationHeld, cleanupFailure)} {
		if stageTaskPrerequisitePending(err) {
			t.Fatal("a failed halt write or release became a quiet hold", err)
		}
	}
	for _, err := range []error{nil, readFailure, stageadmission.ErrAdmissionLeaseBusy,
		errors.New(stageadmission.ErrStageAcceptancePending.Error()),
		errors.New(stageadmission.ErrTaskAcceptancePending.Error())} {
		if stageTaskPrerequisitePending(err) {
			t.Fatal("unclassified or unavailable-authority error became a prerequisite wait", err)
		}
	}
}
