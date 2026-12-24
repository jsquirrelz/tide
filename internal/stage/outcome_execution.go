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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// NewOutcomeExecution binds a separate verifier to already retained input.
// It grants no acceptance, financial reservation or Job authority.
func NewOutcomeExecution(scope *tidev1.Stage, input tidev1.StageArtifactRef, revision tidev1.StageRevisionKey, attempt int32, requestedAt metav1.Time) (*tidev1.StageOutcomeExecution, error) {
	if scope == nil || scope.UID == "" || scope.Spec.ProjectRef.Kind != kindProject || scope.Spec.ProjectRef.UID == "" {
		return nil, fmt.Errorf("stage outcome execution requires observed original ownership")
	}
	id, err := outcomeExecutionID(scope, input, revision, attempt)
	if err != nil {
		return nil, err
	}
	next := &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: id, JobName: id, OwnerUID: string(scope.UID), Input: input, TargetRevision: revision.Revision, Attempt: attempt, State: plannerRequested, RequestedAt: metav1.NewTime(requestedAt.Time.UTC().Truncate(time.Second))}, Revision: revision}
	if err := validateOutcomeExecution(scope, next); err != nil {
		return nil, err
	}
	return next, nil
}

func outcomeExecutionID(scope *tidev1.Stage, input tidev1.StageArtifactRef, revision tidev1.StageRevisionKey, attempt int32) (string, error) {
	digest, err := contentDigest(struct {
		Project  tidev1.ScopeRef         `json:"project"`
		Stage    tidev1.ScopeRef         `json:"stage"`
		Input    tidev1.StageArtifactRef `json:"input"`
		Revision tidev1.StageRevisionKey `json:"revision"`
		Attempt  int32                   `json:"attempt"`
	}{scope.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, input, revision, attempt})
	if err != nil {
		return "", err
	}
	return "tide-stage-outcome-" + digest[:40], nil
}

func validateOutcomeExecution(scope *tidev1.Stage, e *tidev1.StageOutcomeExecution) error {
	if scope == nil || scope.Spec.ProjectRef.Kind != kindProject || scope.Spec.ProjectRef.UID == "" || e == nil || e.Revision.Revision != e.TargetRevision || !validDigest(e.Revision.PlanDigest) || e.Input.Path != outcomeCheckInputPath || e.Input.ExecutionID != "" {
		return fmt.Errorf("stage outcome execution input or revision is invalid")
	}
	id, err := outcomeExecutionID(scope, e.Input, e.Revision, e.Attempt)
	if err != nil {
		return err
	}
	if e.ID != id || e.JobName != id {
		return fmt.Errorf("stage outcome execution identity differs from retained independent input")
	}
	if e.State == plannerRunning && (e.Reservation == nil || e.DispatchStartedAt == nil) {
		return fmt.Errorf("running Stage outcome check requires reservation and dispatch receipts")
	}
	if e.Settled != (e.SettledCostCents != nil) || e.SettledCostCents != nil && *e.SettledCostCents < 0 {
		return fmt.Errorf("stage outcome settlement requires exact nonnegative charged cost")
	}
	return validatePlannerExecution(scope, &e.StagePlannerExecution)
}

// ValidateOutcomeExecutionReceipt checks the identity and internal consistency
// of a historical receipt. It grants no current admission, retained artifact,
// Job, Lease, charge, or Stage acceptance authority.
func ValidateOutcomeExecutionReceipt(scope *tidev1.Stage, e *tidev1.StageOutcomeExecution) error {
	return validateOutcomeExecution(scope, e)
}

// OutcomeExecutionStore preserves authoring status and writes only the separate
// outcome slot. Check must prove the original Project Lease, input/output/Job
// provenance and accounting for every transition. A new attempt also requires
// current sealed admission; replacement requires an immutable charge archive.
// Same-attempt recovery remains possible after rescope or owner deletion.
type OutcomeExecutionStore struct {
	// Supplied only by the intent and result publishers from authenticated inputs.
	verificationAttempts int32
	evaluation           *tidev1.EvaluationSummary
	Reader               client.Reader
	Status               client.SubResourceWriter
	Check                func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error
	CheckReplacement     func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error
	// Commit makes the status update the caller's commit point: Write returns
	// the update response with no readback or Check after it, so a caller that
	// creates a Job next has nothing fallible between its receipt and Create.
	Commit bool
}

func (s OutcomeExecutionStore) Write(ctx context.Context, expected *tidev1.Stage, next *tidev1.StageOutcomeExecution) (*tidev1.Stage, error) {
	return s.write(ctx, expected, next, false)
}

func (s OutcomeExecutionStore) write(ctx context.Context, expected *tidev1.Stage, next *tidev1.StageOutcomeExecution, blocked bool) (*tidev1.Stage, error) {
	if s.Reader == nil || s.Status == nil || s.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("stage outcome execution requires authoritative storage and checks")
	}
	if err := validateOutcomeExecution(expected, next); err != nil {
		return nil, err
	}
	next = next.DeepCopy()
	normalizeOutcomeExecutionTimes(next)
	current, err := s.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if err := s.check(ctx, current, next); err != nil {
		return nil, err
	}
	if apiequality.Semantic.DeepEqual(current.Status.VerificationExecution, next) {
		return current, nil
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("stage changed before outcome execution update")
	}
	if err := validateOutcomeTransition(current.Status.VerificationExecution, next); err != nil {
		return nil, err
	}
	fresh, err := s.read(ctx, current)
	if err != nil {
		return nil, err
	}
	if fresh.ResourceVersion != current.ResourceVersion {
		return nil, ObservationChanged("stage changed during outcome execution validation")
	}
	if err := s.check(ctx, fresh, next); err != nil {
		return nil, err
	}
	s.projectVerificationLoop(fresh, next)
	fresh.Status.VerificationExecution = next
	if blocked {
		if err := markVerificationBlocked(fresh); err != nil {
			return nil, err
		}
	}
	if err := updateExecution(ctx, s.Status, fresh, s.Commit); err != nil {
		return nil, err
	}
	if s.Commit {
		return committedExecution(fresh, fresh.Status.VerificationExecution, next)
	}
	observed, err := s.read(ctx, fresh)
	if err != nil {
		return nil, err
	}
	if !apiequality.Semantic.DeepEqual(observed.Status.VerificationExecution, next) {
		return nil, fmt.Errorf("stage outcome execution readback mismatch")
	}
	if err := s.check(ctx, observed, next); err != nil {
		return nil, err
	}
	return observed, nil
}

func (s OutcomeExecutionStore) read(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var current tidev1.Stage
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion == "" || current.Spec.ProjectRef != expected.Spec.ProjectRef || current.Spec.ParentRef != expected.Spec.ParentRef || current.Spec.ParentAdmission != expected.Spec.ParentAdmission {
		return nil, fmt.Errorf("stage outcome original ownership changed")
	}
	return &current, nil
}

func (s OutcomeExecutionStore) check(ctx context.Context, scope *tidev1.Stage, next *tidev1.StageOutcomeExecution) error {
	if err := validateOutcomeExecution(scope, next); err != nil {
		return err
	}
	old := scope.Status.VerificationExecution
	if old == nil || old.ID != next.ID {
		if !scope.DeletionTimestamp.IsZero() || scope.Spec.Plan == nil || scope.Status.AdmittedRevision == nil || scope.Status.AdmittedRevision.Key != next.Revision || scope.Spec.Plan.Revision != next.Revision.Revision || scope.Spec.Plan.Digest != next.Revision.PlanDigest {
			return fmt.Errorf("new Stage outcome execution requires current sealed revision")
		}
		if old != nil {
			if s.CheckReplacement == nil {
				return fmt.Errorf("stage outcome replacement requires immutable predecessor charge evidence")
			}
			if err := s.CheckReplacement(ctx, scope.DeepCopy(), next.DeepCopy()); err != nil {
				return err
			}
		}
	}
	return s.Check(ctx, scope.DeepCopy(), next.DeepCopy())
}

func validateOutcomeTransition(old, next *tidev1.StageOutcomeExecution) error {
	if old == nil {
		if next.Reservation != nil {
			return fmt.Errorf("initial Stage outcome attempt must be unreserved")
		}
		return validatePlannerTransition(nil, &next.StagePlannerExecution)
	}
	if old.ID == next.ID && (old.Revision != next.Revision || old.SettledCostCents != nil && (next.SettledCostCents == nil || *old.SettledCostCents != *next.SettledCostCents)) {
		return fmt.Errorf("stage outcome revision or acknowledged charge changed")
	}
	return validatePlannerTransition(&old.StagePlannerExecution, &next.StagePlannerExecution)
}

func normalizeOutcomeExecutionTimes(e *tidev1.StageOutcomeExecution) {
	e.RequestedAt = metav1.NewTime(e.RequestedAt.Time.UTC().Truncate(time.Second))
	if e.Reservation != nil {
		e.Reservation.ReservedAt = metav1.NewTime(e.Reservation.ReservedAt.Time.UTC().Truncate(time.Second))
	}
	for _, value := range []*metav1.Time{e.DispatchStartedAt, e.FinishedAt} {
		if value != nil {
			*value = metav1.NewTime(value.Time.UTC().Truncate(time.Second))
		}
	}
}

func (s OutcomeExecutionStore) projectVerificationLoop(fresh *tidev1.Stage, next *tidev1.StageOutcomeExecution) {
	if s.verificationAttempts > 0 && (fresh.Status.VerificationExecution == nil || fresh.Status.VerificationExecution.ID != next.ID) {
		if next.Attempt == 1 {
			fresh.Status.LoopStartedAt = next.RequestedAt.DeepCopy()
			fresh.Status.LoopStatus = &tidev1.LoopStatus{ParentRunID: next.ID, EffectiveMaxIterations: s.verificationAttempts}
		}
		if status := fresh.Status.LoopStatus; status != nil {
			status.Iteration = next.Attempt
			status.LastEvaluation = nil
			status.ExitReason = ""
		}
	}
	if status := fresh.Status.LoopStatus; status != nil && s.evaluation != nil {
		status.LastEvaluation = s.evaluation.DeepCopy()
		if s.evaluation.Decision == "REPAIRABLE" && status.Iteration >= status.EffectiveMaxIterations {
			status.ExitReason = tidev1.ExitIterationsExhausted
		}
	}

}
