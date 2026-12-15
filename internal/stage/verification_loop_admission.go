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

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Even unreadable or indirect retained work holds new membership. Absence of
// the exact native references is distinct from failed historical decoding or a
// Requested API status whose publication was interrupted. Existing membership
// retries use the original event and remain recoverable after work/settlement.
func verifyVerificationLoopNewMemberAbsence(ctx context.Context, repo *gogit.Repository, event *VerificationLoopEvent) error {
	output, archive, err := verificationLoopMemberReferences(event.Member)
	if err != nil {
		return err
	}
	for _, name := range []plumbing.ReferenceName{output, archive} {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := repo.Reference(name, false); err == nil {
			return fmt.Errorf("new verification loop membership cannot follow retained work or charge")
		} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return err
		}
	}
	return nil
}

func verificationLoopMemberReferences(m VerificationLoopMember) (plumbing.ReferenceName, plumbing.ReferenceName, error) {
	var namespace string
	var archive plumbing.ReferenceName
	switch m.Role {
	case verificationLoopOutcome:
		namespace, archive = outcomeOutputNamespace, outcomeSettlementReference(m.Owner.UID, m.ID)
	case "planner":
		namespace, archive = "stage-outputs", plannerSettlementReference(m.Owner.UID, m.ID)
	case "executor":
		namespace, archive = "task-outputs", taskSettlementReference(m.Owner.UID, m.ID)
	case verificationLoopTaskCheck:
		namespace, archive = taskCheckOutputNamespace, taskCheckSettlementReference(m.Owner.UID, m.ID)
	default:
		return "", "", fmt.Errorf("unknown verification loop role")
	}
	scope := &retainedOutputScope{ObjectMeta: metav1.ObjectMeta{UID: types.UID(m.Owner.UID)}, Execution: &tidev1.StagePlannerExecution{ID: m.ID}, ReferenceNamespace: namespace}
	return retainedOutputReference(scope), archive, nil
}
