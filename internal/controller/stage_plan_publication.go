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
	"reflect"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *StageReconciler) publishRecoveredStagePlan(ctx context.Context, expected *tidev1.Stage) error {
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID {
		return fmt.Errorf("stage changed before recovered plan publication")
	}
	e := current.Status.PlannerExecution
	if stagePlannerFailed(&current) {
		return r.holdFailedStagePlanner(ctx, &current)
	}
	if e == nil || e.State != stageExecutionCompleted || !e.Settled {
		return nil
	}
	replacing := isStageRepairPlanner(&current) && (current.Status.AdmittedRevision == nil || current.Status.AdmittedRevision.Key.Revision != e.TargetRevision)
	if !r.StageAdmissionEnabled && (current.Status.AdmittedRevision == nil || replacing) {
		return r.recordStagePublicationHold(ctx, &current, stageAdmissionDisabledReason, "Planner settlement is retained. New revision admission is disabled in this manager")
	}
	repo, err := r.stageRepository(&current)
	if err != nil {
		return err
	}
	// An admitted revision is only reverified. A clean read needs no
	// publication authority and must not contend with new work for the Project
	// Lease; any failure repeats the verification under it. Verification reads
	// its own ancestry, so the Lease path alone reads it here.
	if current.Status.AdmittedRevision != nil && !replacing {
		if _, _, err := stageadmission.VerifyStageMaterialization(ctx, r.APIReader, repo, &current); err == nil {
			return nil
		}
	}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, &current)
	if err != nil {
		return err
	}
	if err := r.holdOutdatedPlan(ctx, &current, ancestry); err != nil {
		return err
	}
	lease, err := acquireStageWork(ctx, "plan-publication", r.APIReader, r.Client, ancestry.Project)
	if err != nil {
		if current.Status.AdmittedRevision == nil && errors.Is(err, errVerificationHalt) {
			message := fmt.Sprintf("Project %s has a verification halt. Inspect the blocked check with tide watch %s --namespace %s", ancestry.Project.Name, ancestry.Project.Name, current.Namespace)
			if patchErr := r.recordStagePublicationHold(ctx, &current, "ProjectVerificationHeld", message); patchErr != nil {
				return errors.Join(err, patchErr)
			}
		}
		return err
	}
	return lease.Run(ctx, func(ctx context.Context) error {
		if current.Status.AdmittedRevision != nil && !replacing {
			if _, _, err := stageadmission.VerifyStageMaterialization(ctx, r.APIReader, repo, &current); err != nil {
				return err
			}
			return lease.Check(ctx)
		}
		return r.holdStagePublication(ctx, &current, r.publishPendingStagePlan(ctx, repo, &current, ancestry, lease))
	})
}

// holdOutdatedPlan parks a plan that waits for approval while work it was
// written from was replaced. No approval can admit it. The operator sends it
// back, and that spec change wakes the Stage.
func (r *StageReconciler) holdOutdatedPlan(ctx context.Context, scope *tidev1.Stage, ancestry *stageadmission.Ancestry) error {
	mode := stageadmission.ResolvePolicy(ancestry.PolicyLayers()...).Policy.Approval.Mode
	if scope.Spec.Plan == nil || scope.Status.AdmittedRevision != nil || stageadmission.PlanChangesPending(scope) || mode == nil || *mode != "required" {
		return nil
	}
	err := stageadmission.CheckPinsCurrent(ctx, r.APIReader, scope)
	if !errors.Is(err, stageadmission.ErrPrerequisiteRevisionChanged) {
		return err
	}
	message := fmt.Sprintf("Revision %d cannot be approved: %v. %s", scope.Spec.Plan.Revision, err, stageadmission.OutdatedPlanRemedy(scope))
	if patchErr := r.recordStagePublicationHold(ctx, scope, stageadmission.PlanOutdatedReason, message); patchErr != nil {
		return patchErr
	}
	return stageadmission.Park(stageadmission.PlanOutdatedReason, errors.New(message))
}

const planRefusedReason = stageadmission.PlanRefusedReason

// holdStagePublication names in Ready the holds that only an operator clears. A
// refused plan stays refused, so it parks. Other results come back unchanged.
func (r *StageReconciler) holdStagePublication(ctx context.Context, current *tidev1.Stage, err error) error {
	if errors.Is(err, stageadmission.ErrNoApprovedProposal) {
		return r.recordStagePublicationHold(ctx, current, stageadmission.NoApprovedProposalReason, "No proposal cleared independent review. Inspect the planning receipts before rescoping.")
	}
	if stageadmission.ProposalRefused(err) {
		err = stageadmission.Park(planRefusedReason, err)
	}
	// Each outlasts any earlier hold, such as ApprovalRequired. A collision
	// names the object to remove, changed inputs name what to restore.
	reported := []string{planRefusedReason, stageadmission.PendingChildCollisionReason, stageadmission.PlanInputsChangedReason}
	if o, ok := stageadmission.OutcomeOf(err); ok && slices.Contains(reported, o.Reason) {
		if patchErr := r.recordStagePublicationHold(ctx, current, o.Reason, err.Error()); patchErr != nil {
			return errors.Join(err, patchErr)
		}
	}
	return err
}

func (r *StageReconciler) publishPendingStagePlan(ctx context.Context, repo *gogit.Repository, current *tidev1.Stage, ancestry *stageadmission.Ancestry, lease *stageadmission.AdmissionLease) error {
	resolved := stageadmission.ResolvePolicy(ancestry.PolicyLayers()...)
	if resolved.UsesPlanningRound() {
		handled, err := r.advanceStageRound(ctx, repo, current, ancestry.Project, lease)
		if handled || err != nil {
			return err
		}
	}
	name, email := resolveAgentIdentity(ancestry.Project, r.Deps.HelmProviderDefaults)
	var batch *stageadmission.PlannerProposal
	var retainedInput *stageadmission.PlannerInput
	publisher := stageadmission.PlannerPlanPublication{Rank: rankStageProposals, Reader: r.APIReader, Writer: r.Client, Repository: repo, AuthorName: name, AuthorEmail: email,
		Check: func(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput) error {
			retainedInput = input
			if err := lease.Check(ctx); err != nil {
				return err
			}
			if err := r.checkStagePlanPublication(ctx, repo, scope, project, input); err != nil {
				return err
			}
			if batch != nil {
				return r.validateStagePlanProposal(ctx, repo, scope, project, batch)
			}
			return nil
		},
		Validate: func(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, proposal *stageadmission.PlannerProposal) error {
			batch = proposal
			if err := r.validateStagePlanProposal(ctx, repo, scope, project, proposal); err != nil {
				return err
			}
			return lease.Check(ctx)
		},
	}
	published, err := publisher.Publish(ctx, current)
	if err != nil {
		return err
	}
	if retainedInput == nil {
		return fmt.Errorf("publication did not verify retained input")
	}
	store := stageadmission.RevisionIntentStore{Repository: repo, Repair: retainedInput.Repair != nil, Changes: retainedInput.Changes != nil, Reader: r.APIReader, Status: r.Status(), Validate: func(ctx context.Context, scope *tidev1.Stage, _ *tidev1.StageAdmissionRecord) error {
		return publisher.Check(ctx, scope, ancestry.Project, retainedInput)
	}}
	pending, err := store.Record(ctx, published, retainedInput.Policy)
	if err != nil {
		return err
	}
	return r.materializeStageChildren(ctx, repo, ancestry.Project, pending, retainedInput.Policy, func(ctx context.Context, current *tidev1.Stage) error {
		return publisher.Check(ctx, current, ancestry.Project, retainedInput)
	})
}

func (r *StageReconciler) recordStagePublicationHold(ctx context.Context, current *tidev1.Stage, reason, message string) error {
	before := current.DeepCopy()
	if !meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{
		Type: "Ready", Status: metav1.ConditionFalse, Reason: reason, Message: message, ObservedGeneration: current.Generation,
	}) {
		return nil
	}
	return r.Status().Patch(ctx, current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

func (r *StageReconciler) checkStagePlanPublication(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput) error {
	admission, err := stageadmission.ReadContainingAdmission(ctx, r.APIReader, repo, scope)
	if err != nil {
		return err
	}
	chain := admission.Ancestry
	if chain.Project.UID != project.UID || chain.Project.ResourceVersion != project.ResourceVersion {
		return fmt.Errorf("publication Project changed")
	}

	containing := &stageadmission.Ancestry{Project: chain.Project, Stages: chain.Stages[:len(chain.Stages)-1]}
	if err := stageadmission.CheckRequiredApprovals(containing); err != nil {
		return fmt.Errorf("%w: %w", errStagePlanningHeld, err)
	}
	if err := checkStagePlanningConditions(ctx, chain, stagePlannerLevel, scope.Name); err != nil {
		return err
	}
	if len(scope.Spec.PlanningPrerequisites) != 0 || len(scope.Spec.ContextRefs) != 0 {
		inventory, graph := admission.Inventory, admission.Graph
		if err := r.checkStagePlannerEvidence(ctx, repo, chain, inventory, graph); err != nil {
			return err
		}
	}
	policy := stageadmission.ResolvePolicy(chain.PolicyLayers()...)
	if err := stageadmission.ValidatePolicy(policy.Policy); err != nil {
		return err
	}
	normalized := scope.DeepCopy()
	normalized.Spec.Plan = input.Scope.PriorPlan.DeepCopy()
	// The model, image and caps that wrote the plan and the limits it was told
	// to fit are its history. validateStagePlanProposal applies current limits.
	base, err := stageadmission.PlanningBase(ctx, r.APIReader, repo, chain)
	if err != nil {
		return fmt.Errorf("%w: planning base: %w", errStagePlanningHeld, err)
	}
	if contained, err := stageadmission.CheckPlannedFrom(ctx, repo, base, input.BaseCommit); err != nil {
		return err
	} else if contained {
		base = input.BaseCommit
	}
	actual, err := stageadmission.NewPlannerInput(normalized, project, policy, input.Provider, input.Image, base, input.TargetRevision, input.Caps, stagePlannerInputAncestry(chain)...)
	if err != nil {
		return err
	}
	actual.Limits = input.Limits
	if input.Repair != nil {
		if !r.StageAdmissionEnabled || !isStageRepairPlanner(scope) {
			return fmt.Errorf("repair publication needs the current rejected revision")
		}
		if err := stageadmission.CheckRepairPublication(ctx, repo, scope, input); err != nil {
			return err
		}
		if err := r.checkStagePlannerSettlementStopped(ctx, scope); err != nil {
			return err
		}
		if err := r.checkStageOutcomeOutputStopped(ctx, scope); err != nil {
			return err
		}
		actual.Repair = input.Repair
		actual.BaseCommit = input.BaseCommit
	} else if isStageRepairPlanner(scope) {
		return fmt.Errorf("repair planner lacks its original evaluation")
	} else if input.Changes != nil {
		if !stageadmission.AnswersPlanChanges(scope, input) {
			return fmt.Errorf("the plan was written for another request to change it")
		}
		if err := r.checkStagePlannerSettlementStopped(ctx, scope); err != nil {
			return err
		}
		actual.Changes = input.Changes
	} else if stageadmission.PlanChangesPending(scope) {
		return fmt.Errorf("a plan sent back for changes cannot be published")
	}
	if err := r.checkPublicationRound(project, input, actual); err != nil {
		return err
	}
	if input.Version == 1 {
		actual.Version, actual.Ancestry = 1, nil
	}
	if err := stageadmission.CheckPlannerInputCurrent(actual, input); err != nil {
		return err
	}
	return fenceStagePlannerAncestry(ctx, r.APIReader, chain)
}

func (r *StageReconciler) validateStagePlanProposal(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, proposal *stageadmission.PlannerProposal) error {
	inventory, err := stageadmission.ReadProjectInventory(ctx, r.APIReader, project)
	if err != nil {
		return err
	}
	chain, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return err
	}
	policy := stageadmission.ResolvePolicy(chain.PolicyLayers()...)
	if isStageRepairPlanner(scope) {
		prior, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
		if err != nil {
			return err
		}
		if prior.Repair == nil || prior.Scope.PriorPlan == nil || !reflect.DeepEqual(prior.Scope.PriorPlan.Acceptance, proposal.Acceptance) {
			return stageadmission.RefuseProposal(fmt.Errorf("repair must preserve original acceptance criteria"))
		}
	}
	if proposal.Tasks != nil {
		for _, child := range proposal.Tasks.Children {
			if child.Spec == nil {
				return fmt.Errorf("task proposal is incomplete")
			}
			spec := tidev1.TaskSpec{Verification: child.Spec.Verification, DeclaredOutputPaths: child.Spec.DeclaredOutputPaths}
			if err := stageadmission.ValidateTaskAcceptanceContract(spec, policy); err != nil {
				return stageadmission.RefuseProposal(fmt.Errorf("task child %s: %w", child.ChildKey, err))
			}
		}
	}
	if err := inventory.ValidatePlannerProposalGraph(scope, scope.Status.PlannerExecution.TargetRevision, policy, proposal); err != nil {
		return stageadmission.RefuseProposal(err)
	}
	if err := r.checkStageTaskProposalConfiguration(project, proposal); err != nil {
		return stageadmission.RefuseProposal(err)
	}
	if err := r.checkStageProposalEvidence(ctx, repo, project, inventory, proposal); err != nil {
		return err
	}
	return fenceStagePlannerAncestry(ctx, r.APIReader, chain)
}

// advanceStageRound runs under the same Project lease as publication. No
// candidate can publish itself. The last slot hands off to the publisher.
func (r *StageReconciler) advanceStageRound(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) (bool, error) {
	current, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		return false, err
	}
	step := current.Round
	if step == nil {
		return false, fmt.Errorf("missing planning round on the settled planner")
	}
	count, err := step.Config.JobCount()
	if err != nil {
		return false, err
	}
	if int64(len(step.Prior))+1 == count {
		return false, nil
	}
	if !r.PlannerDispatchEnabled {
		return true, r.recordStagePublicationHold(ctx, scope, "StageDispatchDisabled", "The planning round is waiting for dispatch to resume")
	}
	if err := r.checkStagePlannerSettlementStopped(ctx, scope); err != nil {
		return true, err
	}
	e := scope.Status.PlannerExecution
	next := &stageadmission.PlannerRoundStep{Prior: append(slices.Clone(step.Prior), e.ID)}
	clock := time.Now
	if current.Repair != nil {
		clock = r.stageOutcomeNow
	}
	requested := metav1.NewTime(clock().UTC().Truncate(time.Second))
	input, owner, err := r.stagePlannerInputAt(ctx, repo, scope, next, requested.Time)
	if err != nil {
		return true, err
	}
	if owner.ResourceVersion != project.ResourceVersion || input.Round == nil || input.Round.ID != step.ID {
		return true, fmt.Errorf("stage planning round changed before next slot")
	}
	if current.Repair != nil {
		_, err = r.ensureStageRepairSlot(ctx, repo, scope, project, lease, input, e.Attempt+1, requested)
		return true, err
	}
	writer := r.stageIntentWriter(repo, project, lease, requested.Time)
	_, err = writer.Ensure(ctx, scope, input, e.Attempt+1, requested)
	return true, err
}

func (r *StageReconciler) checkPublicationRound(project *tidev1.Project, input, actual *stageadmission.PlannerInput) error {
	if !actual.Policy.UsesPlanningRound() && input.Round == nil {
		return nil
	}
	round, err := r.stageRoundConfig(project, actual.Policy)
	if err != nil {
		return err
	}
	if input.Round == nil || round == nil {
		return fmt.Errorf("stage planning strategy changed before publication")
	}
	actual.Round, err = stageadmission.NewPlannerRoundStep(actual, *round, input.Round.Prior)
	if err != nil {
		return err
	}
	if round.Panel != nil {
		// selectProducer already recomputed the ordered material from every
		// settled vote. Only mutable runtime and policy need rebuilding here.
		actual.Round.Merge = slices.Clone(input.Round.Merge)
	}
	return nil
}
