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
	"errors"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Retained terminal usage may precede its API publication and Project debit.
// Authenticate the original transport without reading a mutable work branch.
// Unknown or invalid native transport is a hold, never absent/zero evidence.
func verificationLoopRetainedUsage(ctx context.Context, reader client.Reader, repo *gogit.Repository, member stage.VerificationLoopMember, namespace string) (int64, error) {
	var out dispatch.EnvelopeOut
	var err, missing error
	key := client.ObjectKey{Namespace: namespace, Name: member.Owner.Name}
	if member.Owner.Kind == stageSourceKind {
		var scope tidev1.Stage
		if err := reader.Get(ctx, key, &scope); err != nil {
			return 0, err
		}
		if member.Role == verificationLoopOutcomeRole {
			_, out, err = stage.RecoverOutcomeOutput(ctx, repo, &scope)
			missing = stage.ErrOutcomeOutputMissing
		} else {
			_, out, err = stage.RecoverPlannerOutput(ctx, repo, &scope)
			missing = stage.ErrPlannerOutputMissing
		}
	} else {
		var task tidev1.Task
		if err := reader.Get(ctx, key, &task); err != nil {
			return 0, err
		}
		if member.Role == verificationLoopTaskCheckRole {
			_, out, err = stage.RecoverTaskCheckOutput(ctx, repo, &task)
			missing = stage.ErrTaskCheckOutputMissing
		} else {
			_, out, err = stage.RecoverTaskOutput(ctx, repo, &task)
			missing = stage.ErrTaskOutputMissing
		}
	}
	if errors.Is(err, missing) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if out.TaskUID != member.Owner.UID || out.AttemptID != member.ID || out.Usage.EstimatedCostCents < 0 {
		return 0, fmt.Errorf("verification loop retained usage changed original identity or cost")
	}
	return out.Usage.EstimatedCostCents, nil
}
