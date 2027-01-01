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
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	plannerRequested = "Requested"
	plannerRunning   = "Running"
	plannerCompleted = "Completed"
	plannerFailed    = "Failed"
	plannerUnknown   = "Unknown"
)

// RetryPlannerAnnotation requests a single retry of an exact failed attempt.
// Its value becomes inert when the attempt advances, even on lost responses.
const RetryPlannerAnnotation = "tideproject.k8s/retry-planner"

// PlannerRetryEligible excludes uncertain results, repair and plan changes.
// An operator request alone never proves the archived settlement or authorizes dispatch.
func PlannerRetryEligible(s *tidev1.Stage, id string) bool {
	if s == nil || id == "" || !s.DeletionTimestamp.IsZero() || s.UID == "" || s.Spec.ProjectRef.UID == "" ||
		s.Spec.ParentRef.Kind != "Project" || s.Spec.ProjectRef != s.Spec.ParentRef ||
		s.Spec.Plan != nil || s.Spec.PlanChanges != nil || s.Status.PendingRevision != nil || s.Status.AdmittedRevision != nil ||
		s.Status.Approval != nil || s.Status.Rescope != nil || len(s.Status.Superseded) != 0 || s.Status.VerificationExecution != nil ||
		s.Status.LoopStartedAt != nil || s.Status.LoopStatus != nil {
		return false
	}
	e := s.Status.PlannerExecution
	return e != nil && e.ID == id && e.OwnerUID == string(s.UID) && e.Attempt == 1 && e.TargetRevision == 1 && e.State == plannerFailed &&
		e.Settled && e.SettledCostCents != nil && e.Output != nil && e.Output.ExecutionID == id && e.Output.SourceUID == e.OwnerUID
}

// NewPlannerExecution binds an authoring attempt to already-persisted exact inputs.
// It does not publish intent, authorize dispatch or prove input provenance.
func NewPlannerExecution(scope *tidev1.Stage, input tidev1.StageArtifactRef, revision int64, attempt int32, requestedAt metav1.Time) (*tidev1.StagePlannerExecution, error) {
	if scope == nil || scope.UID == "" || scope.Spec.ProjectRef.UID == "" {
		return nil, fmt.Errorf("planner execution requires observed scope identity")
	}
	digest, err := contentDigest(struct {
		ProjectUID string                  `json:"projectUID"`
		StageUID   string                  `json:"stageUID"`
		Input      tidev1.StageArtifactRef `json:"input"`
		Revision   int64                   `json:"revision"`
		Attempt    int32                   `json:"attempt"`
	}{scope.Spec.ProjectRef.UID, string(scope.UID), input, revision, attempt})
	if err != nil {
		return nil, err
	}
	id := "tide-stage-plan-" + digest[:40]
	next := &tidev1.StagePlannerExecution{ID: id, OwnerUID: string(scope.UID), Input: input, TargetRevision: revision, Attempt: attempt, JobName: id, State: plannerRequested, RequestedAt: metav1.NewTime(requestedAt.Time.UTC().Truncate(time.Second))}
	if err := validatePlannerExecution(scope, next); err != nil {
		return nil, err
	}
	return next, nil
}

// PlannerExecutionStore writes the bounded current attempt using direct reads.
// Check must validate input/output artifacts, observed Job provenance, applicable
// holds/policy/admission and Project Lease ownership for the requested transition.
// Settled additionally requires a durable accounting acknowledgement. The store
// never creates Jobs, retries conflicts or treats a missing Job as a new attempt.
type PlannerExecutionStore struct {
	Reader client.Reader
	Status client.SubResourceWriter
	Check  func(context.Context, *tidev1.Stage, *tidev1.StagePlannerExecution) error
	// Commit makes the status update the caller's commit point: Write returns
	// the update response with no readback or Check after it, so a caller that
	// creates a Job next has nothing fallible between its receipt and Create.
	Commit bool
}

// Write returns lost-response errors to the caller. An explicit retry recognizes
// the same committed record before checking the old resource version and does
// not rewrite its timestamps or unrelated Stage status.
func (s PlannerExecutionStore) Write(ctx context.Context, expected *tidev1.Stage, next *tidev1.StagePlannerExecution) (*tidev1.Stage, error) {
	if s.Reader == nil || s.Status == nil || s.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("planner execution requires authoritative storage and transition checks")
	}
	if err := validatePlannerExecution(expected, next); err != nil {
		return nil, err
	}
	next = next.DeepCopy()
	if next.Reservation != nil {
		next.Reservation.ReservedAt = metav1.NewTime(next.Reservation.ReservedAt.Time.UTC().Truncate(time.Second))
	}
	if next.DispatchStartedAt != nil {
		value := metav1.NewTime(next.DispatchStartedAt.Time.UTC().Truncate(time.Second))
		next.DispatchStartedAt = &value
	}
	next.RequestedAt = metav1.NewTime(next.RequestedAt.Time.UTC().Truncate(time.Second))
	if next.FinishedAt != nil {
		t := metav1.NewTime(next.FinishedAt.Time.UTC().Truncate(time.Second))
		next.FinishedAt = &t
	}
	current, err := s.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if err := s.Check(ctx, current, next); err != nil {
		return nil, err
	}
	if apiequality.Semantic.DeepEqual(current.Status.PlannerExecution, next) {
		return current, nil
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("stage changed before planner execution update")
	}
	if err := validatePlannerTransition(current.Status.PlannerExecution, next); err != nil {
		return nil, err
	}
	fresh, err := s.read(ctx, current)
	if err != nil {
		return nil, err
	}
	if fresh.ResourceVersion != current.ResourceVersion {
		return nil, ObservationChanged("stage changed during planner execution validation")
	}
	if err := s.Check(ctx, fresh, next); err != nil {
		return nil, err
	}
	if next.State == plannerRequested && next.Attempt == 2 && PlannerRetryEligible(fresh, fresh.Annotations[RetryPlannerAnnotation]) {
		meta.SetStatusCondition(&fresh.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: "PlannerRetryRequested", Message: "The first planner failed. A second attempt awaits dispatch", ObservedGeneration: fresh.Generation})
	}
	fresh.Status.PlannerExecution = next
	if err := updateExecution(ctx, s.Status, fresh, s.Commit); err != nil {
		return nil, err
	}
	if s.Commit {
		return committedExecution(fresh, fresh.Status.PlannerExecution, next)
	}
	observed, err := s.read(ctx, fresh)
	if err != nil {
		return nil, err
	}
	if !apiequality.Semantic.DeepEqual(observed.Status.PlannerExecution, next) {
		return nil, fmt.Errorf("planner execution readback mismatch")
	}
	if err := s.Check(ctx, observed, next); err != nil {
		return nil, err
	}
	return observed, nil
}

// committedExecution returns a commit-point update response. The response is
// the server's record of the write itself, not a later observation; a mismatch
// fails closed as an uncertain receipt.
func committedExecution[O, E any](scope O, written, next E) (O, error) {
	if !apiequality.Semantic.DeepEqual(written, next) {
		var zero O
		return zero, fmt.Errorf("execution commit response mismatch")
	}
	return scope, nil
}

func (s PlannerExecutionStore) read(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var current tidev1.Stage
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion == "" || !current.DeletionTimestamp.IsZero() || current.Spec.ProjectRef != expected.Spec.ProjectRef {
		return nil, fmt.Errorf("planner execution owner changed")
	}
	return &current, nil
}

func plannerTerminal(state string) bool {
	return state == plannerCompleted || state == plannerFailed || state == plannerUnknown
}

func validatePlannerExecution(scope *tidev1.Stage, next *tidev1.StagePlannerExecution) error {
	if next == nil || !boundedText(next.ID, 253) || !boundedText(next.OwnerUID, 128) || next.OwnerUID != string(scope.UID) || next.TargetRevision < 1 || next.Attempt < 1 || next.RequestedAt.IsZero() || len(validation.IsDNS1123Label(next.JobName)) != 0 {
		return fmt.Errorf("invalid planner execution identity")
	}
	if err := validatePlannerEvidenceRef(next.Input); err != nil {
		return err
	}
	if next.Input.SourceUID != next.OwnerUID {
		return fmt.Errorf("planner input belongs to another owner")
	}
	if next.State != plannerRequested && next.State != plannerRunning && !plannerTerminal(next.State) {
		return fmt.Errorf("invalid planner execution state")
	}
	if plannerTerminal(next.State) != (next.FinishedAt != nil) || next.State == plannerRunning && next.JobUID == "" || next.State == plannerRequested && next.JobUID != "" || next.Settled && !plannerTerminal(next.State) {
		return fmt.Errorf("incomplete planner execution receipt")
	}
	if next.JobUID != "" && !boundedText(next.JobUID, 128) {
		return fmt.Errorf("invalid planner Job UID")
	}
	if next.SettledCostCents != nil && (!next.Settled || *next.SettledCostCents < 0) {
		return fmt.Errorf("planner charged cost requires exact nonnegative acknowledged settlement")
	}
	if next.FinishedAt != nil && (next.FinishedAt.IsZero() || next.FinishedAt.Before(&next.RequestedAt)) {
		return fmt.Errorf("invalid planner completion time")
	}
	if err := validatePlannerReservation(next); err != nil {
		return err
	}
	return validatePlannerOutput(next)
}

func validatePlannerOutput(next *tidev1.StagePlannerExecution) error {
	if next.State == plannerCompleted && next.Output == nil {
		return fmt.Errorf("completed planner execution requires output")
	}
	if next.Output == nil {
		return nil
	}
	if !plannerTerminal(next.State) || next.Output.SourceUID != next.OwnerUID || next.Output.ExecutionID != next.ID {
		return fmt.Errorf("planner output does not bind terminal execution")
	}
	return validatePlannerEvidenceRef(*next.Output)
}

func validatePlannerTransition(old, next *tidev1.StagePlannerExecution) error {
	if old == nil {
		if next.Attempt != 1 || next.State != plannerRequested || next.JobUID != "" || next.DispatchStartedAt != nil {
			return fmt.Errorf("initial planner attempt must be requested and unbound")
		}
		return nil
	}
	if next.ID != old.ID {
		if !plannerTerminal(old.State) || !old.Settled || next.State != plannerRequested || next.JobUID != "" || next.DispatchStartedAt != nil || int64(next.Attempt) != int64(old.Attempt)+1 || next.TargetRevision < old.TargetRevision {
			return fmt.Errorf("planner replacement requires settled terminal predecessor")
		}
		return nil
	}
	a, b := old.DeepCopy(), next.DeepCopy()
	if err := validatePlannerReservationTransition(old, next); err != nil {
		return err
	}
	a.Reservation, b.Reservation = nil, nil
	a.DispatchStartedAt, b.DispatchStartedAt = nil, nil
	a.State, b.State = "", ""
	a.JobUID, b.JobUID = "", ""
	a.FinishedAt, b.FinishedAt = nil, nil
	a.Output, b.Output = nil, nil
	a.Settled, b.Settled = false, false
	a.SettledCostCents, b.SettledCostCents = nil, nil
	if !apiequality.Semantic.DeepEqual(a, b) {
		return fmt.Errorf("planner execution inputs are immutable")
	}
	if old.JobUID != "" && old.JobUID != next.JobUID || old.Settled && !next.Settled || old.State == plannerRunning && next.State == plannerRequested {
		return fmt.Errorf("planner execution cannot rewind")
	}
	if old.SettledCostCents != nil && (next.SettledCostCents == nil || *old.SettledCostCents != *next.SettledCostCents) {
		return fmt.Errorf("planner acknowledged charge cannot change")
	}
	if plannerTerminal(old.State) && (old.State != next.State || !apiequality.Semantic.DeepEqual(old.FinishedAt, next.FinishedAt) || !apiequality.Semantic.DeepEqual(old.Output, next.Output)) {
		return fmt.Errorf("planner terminal receipt is immutable")
	}
	return nil
}

func validatePlannerReservation(next *tidev1.StagePlannerExecution) error {
	if next.Reservation != nil {
		r := next.Reservation
		if r.Cents < 1 || r.ReservedAt.IsZero() || r.ReservedAt.Before(&next.RequestedAt) || next.FinishedAt != nil && next.FinishedAt.Before(&r.ReservedAt) {
			return fmt.Errorf("invalid planner reservation receipt")
		}
		if next.State == plannerRunning && next.DispatchStartedAt == nil {
			return fmt.Errorf("reserved planner requires dispatch receipt")
		}
	}
	if next.DispatchStartedAt != nil {
		if next.Reservation == nil || next.DispatchStartedAt.IsZero() || next.DispatchStartedAt.Before(&next.Reservation.ReservedAt) || next.FinishedAt != nil && next.FinishedAt.Before(next.DispatchStartedAt) {
			return fmt.Errorf("invalid planner dispatch receipt")
		}
	}
	return nil
}

func validatePlannerReservationTransition(old, next *tidev1.StagePlannerExecution) error {
	if old.Reservation != nil && !apiequality.Semantic.DeepEqual(old.Reservation, next.Reservation) {
		return fmt.Errorf("planner reservation receipt is immutable")
	}
	if old.Reservation == nil && next.Reservation != nil && (old.State != plannerRequested || next.State != plannerRequested) {
		return fmt.Errorf("planner reservation must precede execution")
	}
	if old.DispatchStartedAt != nil && !apiequality.Semantic.DeepEqual(old.DispatchStartedAt, next.DispatchStartedAt) {
		return fmt.Errorf("planner dispatch receipt is immutable")
	}
	if old.DispatchStartedAt == nil && next.DispatchStartedAt != nil && (old.State != plannerRequested || next.State != plannerRequested || old.Reservation == nil) {
		return fmt.Errorf("planner dispatch requires a durable reservation")
	}
	return nil
}
