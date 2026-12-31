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
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PlanChangesRequestedReason is the readiness reason of a Stage whose plan was
// sent back and whose planner has not answered yet.
const PlanChangesRequestedReason = "PlanChangesRequested"

const planChangesFeedbackMaxChars = 16384

// PlannerChanges gives a planner the plan an operator sent back. Refused is the
// exact retained proposal, so the revision starts from it and not from memory.
type PlannerChanges struct {
	Request tidev1.StagePlanChanges `json:"request"`
	Refused PlannerReview           `json:"refused"`
}

// PlanChangesPending reports that the Stage's current plan was sent back. The
// next revision ends it; the request then remains as inert provenance.
func PlanChangesPending(scope *tidev1.Stage) bool {
	if scope == nil || scope.Spec.PlanChanges == nil || scope.Spec.Plan == nil {
		return false
	}
	plan := scope.Spec.Plan
	return scope.Spec.PlanChanges.Target == tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}
}

// AnswersPlanChanges reports whether a planner input was written for the
// Stage's latest request. A repeated request needs a planner of its own.
func AnswersPlanChanges(scope *tidev1.Stage, input *PlannerInput) bool {
	return scope != nil && scope.Spec.PlanChanges != nil && input != nil && input.Changes != nil &&
		input.TargetRevision == scope.Spec.PlanChanges.Target.Revision+1 &&
		apiequality.Semantic.DeepEqual(input.Changes.Request, *scope.Spec.PlanChanges)
}

// ValidatePlanChangesRequest admits a request against the observed Stage. Only
// a planner's first plan qualifies, while required approval still holds it: no
// child exists yet, so nothing has to stop, settle or be superseded.
func ValidatePlanChangesRequest(ctx context.Context, reader client.Reader, scope *tidev1.Stage, request *tidev1.StagePlanChanges) error {
	if scope == nil || request == nil {
		return fmt.Errorf("plan changes require a Stage and a request")
	}
	if strings.TrimSpace(request.Feedback) == "" || !boundedText(request.Feedback, planChangesFeedbackMaxChars) {
		return fmt.Errorf("plan changes require feedback of at most %d characters", planChangesFeedbackMaxChars)
	}
	if strings.TrimSpace(request.Actor) == "" || !boundedText(request.Actor, 253) || request.RequestedAt.IsZero() {
		return fmt.Errorf("plan changes require an actor and a request time")
	}
	if scope.Status.AdmittedRevision != nil {
		return fmt.Errorf("this Stage has an admitted revision. Replace it with tide rescope")
	}
	if scope.Status.VerificationExecution != nil {
		return fmt.Errorf("this plan repairs work that a check has judged, and the repair window started with that check. It cannot be sent back yet: approve it, then replace it with tide rescope")
	}
	plan, pending := scope.Spec.Plan, scope.Status.PendingRevision
	if plan == nil || pending == nil || pending.Seal != "" || pending.Key != request.Target ||
		pending.Key != (tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}) ||
		pending.Artifact != plan.Artifact || pending.Manifest != plan.ChildrenManifest {
		return fmt.Errorf("the requested revision and digest are not the plan that waits for approval; inspect again")
	}
	if plan.Artifact.ExecutionID == "" {
		return fmt.Errorf("a supplied plan has no planner to send it back to; correct it where it was authored")
	}
	ancestry, err := ReadAncestry(ctx, reader, scope)
	if err != nil {
		return err
	}
	policy := ResolvePolicy(ancestry.PolicyLayers()...)
	if err := ValidatePolicy(policy.Policy); err != nil {
		return err
	}
	digest, err := PolicyDigest(policy)
	if err != nil {
		return err
	}
	if *policy.Policy.Approval.Mode != approvalModeRequired || pending.EffectivePolicyDigest != digest {
		return fmt.Errorf("plan changes need the approval policy that holds this plan to be required and unchanged")
	}
	if ApprovalMatches(scope, digest) {
		// An approval cannot carry a plan whose prerequisite was replaced since.
		if err := CheckPinsCurrent(ctx, reader, scope); err == nil {
			return fmt.Errorf("the plan is already approved")
		} else if !errors.Is(err, ErrPrerequisiteRevisionChanged) {
			return err
		}
	}
	if PlanChangesPending(scope) && !replanningStopped(scope) {
		return fmt.Errorf("changes are already requested for this plan, and its planner has not finished")
	}
	return nil
}

// replanningStopped reports a planner that answered the current request and
// ended without a revision. Nothing retries it, so another request may.
func replanningStopped(scope *tidev1.Stage) bool {
	e := scope.Status.PlannerExecution
	if e == nil || !e.Settled || e.TargetRevision != scope.Spec.PlanChanges.Target.Revision+1 {
		return false
	}
	if e.State != plannerCompleted {
		return true
	}
	ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
	return ready != nil && ready.ObservedGeneration == scope.Generation && StopOf(ready.Reason) != NotStopped
}

// NewPlannerChanges reads the refused proposal from the settlement of the
// planner that produced the current plan.
func NewPlannerChanges(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*PlannerChanges, error) {
	if !PlanChangesPending(scope) {
		return nil, fmt.Errorf("plan changes were not requested for the current plan")
	}
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	var producer PlannerRoundReceipt
	if _, _, err := readPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, scope.Spec.Plan.Artifact.ExecutionID, &producer); err != nil {
		return nil, fmt.Errorf("read the refused plan: %w", err)
	}
	if producer.Execution.Output == nil || producer.Output == nil || len(producer.Output.StageProposal) == 0 {
		return nil, fmt.Errorf("the refused plan retains no proposal")
	}
	return &PlannerChanges{Request: *scope.Spec.PlanChanges.DeepCopy(),
		Refused: PlannerReview{Output: *producer.Execution.Output, Proposal: string(producer.Output.StageProposal)}}, nil
}

// CheckPlanChangesFit refuses a request whose planner input would exceed its
// byte limit. The request voids approval of the plan, so finding this out later
// would leave a plan that can be neither approved nor revised.
func CheckPlanChangesFit(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, request *tidev1.StagePlanChanges) error {
	return checkPlanChangesFit(ctx, repo, scope, request, plannerInputMaxBytes)
}

func checkPlanChangesFit(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, request *tidev1.StagePlanChanges, limit int) error {
	requested := scope.DeepCopy()
	requested.Spec.PlanChanges = request
	changes, err := NewPlannerChanges(ctx, repo, requested)
	if err != nil {
		return err
	}
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	_, author, err := ReadPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, scope.Spec.Plan.Artifact.ExecutionID)
	if err != nil {
		return err
	}
	input, err := ReadPlannerInputArtifact(ctx, repo, owner, author.Execution.Input)
	if err != nil {
		return err
	}
	// The next input is the author's, with the plan and the request added.
	input.Round, input.Changes, input.Scope.PriorPlan = nil, changes, scope.Spec.Plan
	raw, err := canonicalJSON(input)
	if err != nil {
		return err
	}
	if len(raw) > limit {
		return fmt.Errorf("the plan and the feedback are too large to send back: a planner reads at most %d bytes and they need %d. Shorten the feedback, or approve the plan and replace it with tide rescope", limit, len(raw))
	}
	return nil
}

func validatePlannerChanges(input *PlannerInput) error {
	changes := input.Changes
	if changes == nil {
		return nil
	}
	prior, request := input.Scope.PriorPlan, changes.Request
	if input.Version != 2 || input.Repair != nil || prior == nil || request.Target != (tidev1.StageRevisionKey{Revision: prior.Revision, PlanDigest: prior.Digest}) ||
		input.TargetRevision != prior.Revision+1 || strings.TrimSpace(request.Feedback) == "" || !boundedText(request.Feedback, planChangesFeedbackMaxChars) ||
		!boundedText(request.Actor, 253) || request.RequestedAt.IsZero() ||
		changes.Refused.Output.SourceUID != input.Stage.UID || changes.Refused.Output.ExecutionID == "" || changes.Refused.Output.ExecutionID != prior.Artifact.ExecutionID ||
		!json.Valid([]byte(changes.Refused.Proposal)) {
		return fmt.Errorf("invalid Stage plan changes binding")
	}
	return validatePlannerEvidenceRef(changes.Refused.Output)
}

// ValidatePlanChangesPublication is the admission-time proof that a plan
// replaces the one that was sent back and nothing else.
func ValidatePlanChangesPublication(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, plan *tidev1.StagePlanBinding, policy ResolvedPolicy) error {
	if !PlanChangesPending(scope) || plan == nil || plan.Revision != scope.Spec.PlanChanges.Target.Revision+1 || scope.Status.AdmittedRevision != nil {
		return fmt.Errorf("the plan does not answer the requested changes")
	}
	input, err := ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	if err := preserveChecks(scope.Spec.Plan, plan, ""); err != nil {
		return err
	}
	if !AnswersPlanChanges(scope, input) {
		return fmt.Errorf("the plan was written for another request")
	}
	if policy.UsesPlanningRound() {
		return ValidatePlanningRoundPlan(ctx, repo, scope, plan, policy)
	}
	return ValidatePlannerPlan(scope, plan)
}

var errPlanChangesRevision = errors.New("requested plan changes must replace exactly the pending revision they name")

func (s RevisionIntentStore) validateChangedRevision(ctx context.Context, current *tidev1.Stage, plan *tidev1.StagePlanBinding, policy ResolvedPolicy) error {
	request, pending := current.Spec.PlanChanges, current.Status.PendingRevision
	if request == nil || pending == nil || pending.Key != request.Target || pending.Seal != "" || current.Status.AdmittedRevision != nil || plan.Revision != request.Target.Revision+1 {
		return errPlanChangesRevision
	}
	if policy.UsesPlanningRound() {
		if s.Repository == nil {
			return fmt.Errorf("a changed planning round requires the retained planner repository")
		}
		return ValidatePlanningRoundPlan(ctx, s.Repository, current, plan, policy)
	}
	return ValidatePlannerPlan(current, plan)
}
