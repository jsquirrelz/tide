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

package operator

import (
	"context"
	"fmt"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// StagePlanChangesOptions names the exact plan an operator reviewed and what
// has to change in it.
type StagePlanChangesOptions struct {
	StageApprovalOptions
	Feedback string
}

// ValidateStagePlanChanges checks the request alone and returns the Stage's name.
func ValidateStagePlanChanges(target string, options StagePlanChangesOptions) (string, error) {
	name, err := ValidateStageApproval(target, options.StageApprovalOptions)
	if err != nil || strings.TrimSpace(options.Feedback) == "" {
		return "", fmt.Errorf("tide: requesting plan changes requires stage/name, --revision, --digest, --actor, " +
			"--expected-uid, --project-uid, --generation and --feedback or --feedback-file")
	}
	return name, nil
}

// RequestStagePlanChanges sends the plan that waits for approval back to its
// planner. It fences the reviewed snapshot as ApproveStage does. Kubernetes RBAC
// authorizes the spec write, and the Stage webhook repeats every check. A replay
// of a recorded request succeeds without writing.
func RequestStagePlanChanges(ctx context.Context, c client.Client, ns, target string, options StagePlanChangesOptions) error {
	name, err := ValidateStagePlanChanges(target, options)
	if err != nil {
		return err
	}
	if ns == "" {
		return fmt.Errorf("tide: requesting plan changes requires a namespace")
	}
	request := &tidev1.StagePlanChanges{
		Target:   tidev1.StageRevisionKey{Revision: options.Revision, PlanDigest: options.Digest},
		Feedback: options.Feedback, Actor: options.Actor, RequestedAt: metav1.Now(),
	}
	key := client.ObjectKey{Namespace: ns, Name: name}
	var observed tidev1.Stage
	if err := c.Get(ctx, key, &observed); err != nil {
		return err
	}
	// The recorded request moved the generation, so a replay is recognized
	// before the fence.
	if prior := observed.Spec.PlanChanges; prior != nil && string(observed.UID) == options.UID &&
		observed.Spec.ProjectRef.UID == options.ProjectUID && observed.Generation != options.Generation &&
		prior.Target == request.Target && prior.Feedback == request.Feedback && prior.Actor == request.Actor {
		return nil
	}
	fence := func(stage *tidev1.Stage) error { return checkReviewedPlan(stage, options.StageApprovalOptions) }
	return WriteFenced(ctx, c, key, fence, func(stage *tidev1.Stage) error {
		if err := stageadmission.ValidatePlanChangesRequest(ctx, c, stage, request); err != nil {
			return fmt.Errorf("tide: %w", err)
		}
		original := stage.DeepCopy()
		stage.Spec.PlanChanges = request
		patch := client.MergeFromWithOptions(original, client.MergeFromWithOptimisticLock{})
		if err := c.Patch(ctx, stage, patch); err != nil {
			return fmt.Errorf("tide: requesting plan changes failed; inspect again before retrying: %w", err)
		}
		return nil
	})
}
