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
	"fmt"
	"reflect"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PlannerPlanStore publishes a validated artifact binding for a settled authoring
// attempt. Validate must verify retained output and artifacts, exact immutable
// input, current policy/ancestry, whole-batch semantics and the Project Lease.
// Publication does not approve the plan, create children or publish admission.
type PlannerPlanStore struct {
	// Set only by publication after authenticating the full voting history.
	selected *tidev1.StagePlannerExecution
	Reader   client.Reader
	Writer   client.Writer
	Validate func(context.Context, *tidev1.Stage, *tidev1.StagePlanBinding) error
}

// Publish returns uncertain writes without retrying. An explicit retry of the
// same binding recognizes a committed write without replacing other fields.
func (s PlannerPlanStore) Publish(ctx context.Context, expected *tidev1.Stage, binding *tidev1.StagePlanBinding) (*tidev1.Stage, error) {
	if s.Reader == nil || s.Writer == nil || s.Validate == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || binding == nil {
		return nil, fmt.Errorf("planner plan publication requires observed identity, storage and validation")
	}
	binding = binding.DeepCopy()
	current, err := s.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(current.Status.PlannerExecution, expected.Status.PlannerExecution) {
		return nil, fmt.Errorf("planner execution changed before plan publication")
	}
	producer := current.Status.PlannerExecution
	if s.selected != nil {
		producer = s.selected
	}
	if err := validatePlannerProducer(current, binding, producer); err != nil {
		return nil, err
	}
	if err := s.Validate(ctx, current.DeepCopy(), binding.DeepCopy()); err != nil {
		return nil, err
	}
	if reflect.DeepEqual(current.Spec.Plan, binding) {
		return current, nil
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("stage changed before plan publication")
	}
	if current.Spec.Plan != nil && current.Spec.Plan.Revision >= binding.Revision {
		return nil, fmt.Errorf("planner plan cannot replace or rewind a revision")
	}
	fresh, err := s.read(ctx, current)
	if err != nil {
		return nil, err
	}
	if fresh.ResourceVersion != current.ResourceVersion {
		return nil, ObservationChanged("stage changed during plan validation")
	}
	if err := s.Validate(ctx, fresh.DeepCopy(), binding.DeepCopy()); err != nil {
		return nil, err
	}
	patch := client.MergeFromWithOptions(fresh.DeepCopy(), client.MergeFromWithOptimisticLock{})
	fresh.Spec.Plan = binding
	if err := s.Writer.Patch(ctx, fresh, patch); err != nil {
		return nil, fmt.Errorf("publish planner plan: %w", err)
	}
	observed, err := s.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(observed.Spec.Plan, binding) || !reflect.DeepEqual(observed.Status.PlannerExecution, expected.Status.PlannerExecution) {
		return nil, fmt.Errorf("planner plan read-back changed")
	}
	return observed, nil
}

func (s PlannerPlanStore) read(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, error) {
	var current tidev1.Stage
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion == "" || current.Spec.ProjectRef != expected.Spec.ProjectRef || !current.DeletionTimestamp.IsZero() {
		return nil, fmt.Errorf("planner plan Stage identity changed or is deleting")
	}
	return &current, nil
}

// ValidatePlannerPlan binds a proposed publication to the observed, settled
// planner. The publisher must still verify the committed content and policy.
func ValidatePlannerPlan(scope *tidev1.Stage, binding *tidev1.StagePlanBinding) error {
	if scope == nil || binding == nil {
		return fmt.Errorf("planner plan requires a Stage and binding")
	}
	return validatePlannerProducer(scope, binding, scope.Status.PlannerExecution)
}

func validatePlannerProducer(scope *tidev1.Stage, binding *tidev1.StagePlanBinding, e *tidev1.StagePlannerExecution) error {
	if e == nil || e.State != plannerCompleted || !e.Settled || e.Output == nil || e.FinishedAt == nil || e.JobUID == "" || e.DispatchStartedAt == nil || e.Reservation == nil || e.OwnerUID != string(scope.UID) || e.ID == "" || binding.Revision < 1 || binding.Revision != e.TargetRevision {
		return fmt.Errorf("planner plan requires the completed settled producer and target revision")
	}
	if !validDigest(binding.Digest) || binding.ChildMode != childModeStages && binding.ChildMode != childModeTasks {
		return fmt.Errorf("invalid planner plan binding")
	}
	if err := validatePlannerAcceptance(binding.Acceptance, binding.NoWork); err != nil {
		return err
	}
	for _, ref := range []tidev1.StageArtifactRef{binding.Artifact, binding.ChildrenManifest, *e.Output} {
		if err := validatePlannerEvidenceRef(ref); err != nil {
			return err
		}
		if ref.SourceUID != string(scope.UID) || ref.ExecutionID != e.ID {
			return fmt.Errorf("planner plan artifact producer changed")
		}
	}
	if binding.Artifact.Path != "plan.md" || binding.ChildrenManifest.Path != "manifest.json" || binding.Artifact.Commit != binding.ChildrenManifest.Commit {
		return fmt.Errorf("planner plan artifacts do not share the complete committed batch")
	}
	return nil
}
