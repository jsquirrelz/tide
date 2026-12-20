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
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Preparation records only the initial independent intent. Replacement and
// repair require a qualified loop ledger and stopped predecessor authority.
func (r *StageReconciler) prepareStageOutcomeWithLease(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, lease *stageadmission.AdmissionLease) (*tidev1.Stage, error) {
	replacing := preparingRepairOutcome(scope)
	if !replacing && scope != nil && scope.Status.VerificationExecution != nil {
		prepared, err := r.readPreparedStageOutcome(ctx, repo, scope, lease)
		if !errors.Is(err, stageadmission.ErrVerificationLoopMissing) {
			return prepared, err
		}
		// Recover missing membership through the original checked writer. No
		// read-only proof grants permission to publish or reserve work.
	}
	input, project, err := timedAdmissionPair(ctx, "preparation-input", func() (*stageadmission.OutcomeCheckInput, *tidev1.Project, error) {
		return r.stageOutcomePreparationInput(ctx, repo, scope, lease)
	})
	if err != nil {
		return nil, err
	}
	if err := r.checkStageOutcomeEndpointCapacity(ctx, scope, input.Provider); err != nil {
		return nil, err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	writer := stageadmission.OutcomeIntentWriter{Reader: r.APIReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email,
		Check: func(ctx context.Context, observed *gogit.Repository, current *tidev1.Stage, expected *stageadmission.OutcomeCheckInput) error {
			actual, _, err := r.stageOutcomePreparationInput(ctx, observed, current, lease)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(actual, expected) {
				return fmt.Errorf("stage outcome preparation input changed")
			}
			return lease.Check(ctx)
		},
	}
	attempt := int32(1)
	if old := scope.Status.VerificationExecution; old != nil {
		attempt = old.Attempt
		if replacing {
			attempt++
			writer.CheckReplacement = func(ctx context.Context, current *tidev1.Stage, next *tidev1.StageOutcomeExecution) error {
				if !r.StageAdmissionEnabled || !isStageRepairPlanner(current) || next.Attempt != attempt || attempt > input.Subject.Policy.VerificationAttempts() {
					return fmt.Errorf("independent repair evaluation requires current enabled admission and remaining attempts")
				}
				planner, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, current)
				if err != nil {
					return err
				}
				if err := stageadmission.CheckRepairPublication(ctx, repo, current, planner); err != nil {
					return err
				}
				if err := r.checkStageOutcomeOutputStopped(ctx, current); err != nil {
					return err
				}
				if err := r.checkStagePlannerSettlementStopped(ctx, current); err != nil {
					return err
				}
				return lease.CheckProject(ctx, project)
			}
		}
	}
	requestedAt := metav1.NewTime(r.stageOutcomeNow())
	prepared, err := stageadmission.MeasureAdmission(ctx, "intent-persist", func() (*tidev1.Stage, error) { return writer.Ensure(ctx, scope, input, attempt, requestedAt) })
	if err != nil {
		return nil, err
	}
	event, err := stageadmission.OutcomeLoopEvent(ctx, repo, prepared, input)
	if err != nil {
		return nil, err
	}
	loopWriter := stageadmission.VerificationLoopWriter{Reader: r.APIReader, Repository: repo, AuthorName: name, AuthorEmail: email,
		Check: func(ctx context.Context, current *tidev1.Stage, _ *stageadmission.VerificationLoopEvent) error {
			return writer.Check(ctx, repo, current, input)
		}}
	if _, err := stageadmission.MeasureAdmission(ctx, "loop-append", func() (*tidev1.StageArtifactRef, error) { return loopWriter.Append(ctx, prepared, event) }); err != nil {
		return nil, err
	}
	return prepared, nil
}

// An exact retained intent and loop require current read authority, not the
// mutation callbacks for creating either record. The dispatch reader starts
// one independent native observation, authenticates the input and membership,
// and computes the complete current preparation input once. Financial and Job
// writes retain their separate checks after this read-only observation ends.
func (r *StageReconciler) readPreparedStageOutcome(ctx context.Context, repo *gogit.Repository, expected *tidev1.Stage, lease *stageadmission.AdmissionLease) (*tidev1.Stage, error) {
	if r.APIReader == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || lease == nil {
		return nil, fmt.Errorf("stage outcome preparation requires authoritative retained identity")
	}
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion == "" || current.Spec.ProjectRef != expected.Spec.ProjectRef || current.Spec.ParentRef != expected.Spec.ParentRef || current.Spec.ParentAdmission != expected.Spec.ParentAdmission || current.Status.VerificationExecution == nil {
		return nil, fmt.Errorf("stage outcome original ownership changed")
	}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, &current)
	if err != nil {
		return nil, err
	}
	read, err := r.readStageOutcomeDispatchInput(ctx, repo, &current, ancestry.Project, lease)
	if err != nil {
		return nil, err
	}
	if err := read.loop.Check(ctx, repo); err != nil {
		return nil, err
	}
	if err := r.checkStageOutcomeEndpointCapacity(ctx, &current, read.input.Provider); err != nil {
		return nil, err
	}
	var fresh tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(&current), &fresh); err != nil {
		return nil, err
	}
	if err := stageadmission.FenceVersion("stage outcome current owner changed during preparation", &current, &fresh, reflect.DeepEqual(&current, &fresh)); err != nil {
		return nil, err
	}
	return &fresh, lease.CheckProject(ctx, ancestry.Project)
}

func (r *StageReconciler) stageOutcomeNow() time.Time {
	if r.OutcomeNow != nil {
		return r.OutcomeNow()
	}
	return time.Now()
}

func (r *StageReconciler) stageOutcomePreparationInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, lease *stageadmission.AdmissionLease) (*stageadmission.OutcomeCheckInput, *tidev1.Project, error) {
	if !r.OutcomeDispatchEnabled || r.APIReader == nil || r.Deps.Reservations == nil || repo == nil || scope == nil || lease == nil || r.Deps.ReserveEstimateCents <= 0 {
		return nil, nil, fmt.Errorf("stage outcome preparation requires enabled admission and authoritative recovered dependencies")
	}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return nil, nil, err
	}
	project := ancestry.Project
	if err := lease.CheckProject(ctx, project); err != nil {
		return nil, nil, err
	}
	if err := r.checkStageOutcomePreparationGates(ctx, scope, ancestry); err != nil {
		return nil, nil, err
	}
	provider, image, caps, err := r.stageOutcomePreparationRuntime(project, scope, stageadmission.ResolvePolicy(ancestry.PolicyLayers()...))
	if err != nil {
		return nil, nil, err
	}
	refs, err := r.jobAuthority().stageCredentialRefsForProvider(ctx, project, provider)
	if err != nil {
		return nil, nil, err
	}
	pvc, err := r.jobAuthority().stageDispatchWorkspace(ctx, scope.Namespace, r.SharedPVCName)
	if err != nil {
		return nil, nil, err
	}
	input, err := stageadmission.NewOutcomeCheckInput(ctx, r.APIReader, repo, scope, provider, image, caps)
	if err != nil {
		return nil, nil, err
	}
	freshRefs, err := r.jobAuthority().stageCredentialRefsForProvider(ctx, project, provider)
	if err != nil {
		return nil, nil, err
	}
	if !reflect.DeepEqual(refs, freshRefs) {
		return nil, nil, fmt.Errorf("stage outcome credential identities changed during preparation")
	}
	freshPVC, err := r.jobAuthority().stageDispatchWorkspace(ctx, scope.Namespace, r.SharedPVCName)
	if err != nil {
		return nil, nil, err
	}
	if err := stageadmission.FenceVersion("stage outcome workspace changed during preparation", pvc, freshPVC, true); err != nil {
		return nil, nil, err
	}
	if err := fenceStagePlannerAncestry(ctx, r.APIReader, ancestry); err != nil {
		return nil, nil, err
	}
	return input, project, lease.CheckProject(ctx, project)
}

func (r *StageReconciler) checkStageOutcomePreparationGates(ctx context.Context, scope *tidev1.Stage, ancestry *stageadmission.Ancestry) error {
	project := ancestry.Project
	if !slices.Contains(scope.Finalizers, budget.StageAccountingFinalizer) || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) || project.Status.Budget.PendingUsage != nil || !r.Deps.Reservations.RecoveryReady() {
		return fmt.Errorf("stage outcome preparation requires recovered Project and Stage accounting protection")
	}
	if e := scope.Status.VerificationExecution; e != nil && e.Attempt != 1 && (e.Attempt < 1 || scope.Status.PlannerExecution == nil || scope.Status.AdmittedRevision == nil || scope.Status.AdmittedRevision.Key != e.Revision && !isStageRepairPlanner(scope)) {
		return fmt.Errorf("stage outcome replacement requires an admitted repair plan")
	}
	for _, ancestor := range ancestry.Stages {
		if pending := ancestor.Status.PendingRevision; pending != nil && (ancestor.Status.AdmittedRevision == nil || pending.Key != ancestor.Status.AdmittedRevision.Key) {
			return fmt.Errorf("stage outcome waits for current revision admission")
		}
		if e := ancestor.Status.PlannerExecution; e != nil && !e.Settled {
			return fmt.Errorf("stage outcome waits for planner settlement")
		}
	}
	if project.Spec.MCP != nil || project.Spec.Memory != nil && project.Spec.Memory.Mode != stageMemoryDisabled {
		return fmt.Errorf("stage outcome MCP and memory authority remain unqualified")
	}
	if err := stageadmission.VerifyOutcomeCapacity(ctx, r.APIReader, scope, defaultVerifierConcurrencyCap); err != nil {
		return err
	}
	return verifyNativeVerifierWorkers(ctx, r.APIReader, project)
}

func (r *StageReconciler) stageOutcomePreparationRuntime(project *tidev1.Project, scope *tidev1.Stage, policy stageadmission.ResolvedPolicy) (dispatch.ProviderSpec, string, dispatch.Caps, error) {
	provider, image, caps, err := r.resolveStageOutcomeRuntime(project, scope)
	if err != nil {
		return dispatch.ProviderSpec{}, "", dispatch.Caps{}, err
	}
	estimate := r.Deps.ReserveEstimateCents
	if endpoint := provider.Endpoint; endpoint != nil {
		estimate = max(estimate, endpoint.ReserveCents)
	}
	// This is only the initial attempt estimate. Descendant charges cannot stand
	// in for an eventual verification/repair loop's immutable baseline ledger.
	if verification := policy.Policy.Verification; verification != nil {
		if verification.BudgetCents != nil && estimate > *verification.BudgetCents {
			return dispatch.ProviderSpec{}, "", dispatch.Caps{}, fmt.Errorf("stage outcome initial estimate exceeds verification loop budget")
		}
	}
	caps, err = stageOutcomeRuntimeCaps(caps, policy)
	return provider, image, caps, err
}

// Pin the same worker duration for new preparation and completed-work validation.
// This calculation requires no reservation estimate or remaining time now.
func stageOutcomeRuntimeCaps(caps dispatch.Caps, policy stageadmission.ResolvedPolicy) (dispatch.Caps, error) {
	if verification := policy.Policy.Verification; verification != nil && verification.MaxDuration != nil {
		seconds := verification.MaxDuration.Duration / time.Second
		activationSeconds := min(int64(stageJobActivationWindow/time.Second), int64(seconds/4))
		workerSeconds := int64(seconds) - podjob.DefaultWallClockGraceSeconds - activationSeconds
		if workerSeconds < 1 {
			return dispatch.Caps{}, fmt.Errorf("stage outcome loop duration cannot contain worker, Job grace and bounded activation")
		}
		caps.WallClockSeconds = min(caps.WallClockSeconds, int(workerSeconds))
	}
	return caps, nil
}

func preparingRepairOutcome(scope *tidev1.Stage) bool {
	return scope != nil && isStageRepairPlanner(scope) && scope.Status.AdmittedRevision != nil &&
		scope.Status.AdmittedRevision.Key.Revision == scope.Status.PlannerExecution.TargetRevision
}

// Preparation-only callers may lack worker admission configuration. Dispatch
// preparation runs this read-only preflight once; it grants nothing, and Job
// creation repeats the binding capacity check under the admission lock.
func (r *StageReconciler) checkStageOutcomeEndpointCapacity(ctx context.Context, scope *tidev1.Stage, provider dispatch.ProviderSpec) error {
	if r.Deps.EndpointAdmission == nil {
		return nil
	}
	var existing *batchv1.Job
	if e := scope.Status.VerificationExecution; e != nil && e.DispatchStartedAt != nil {
		var job batchv1.Job
		err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job)
		if err != nil && !apierrors.IsNotFound(err) {
			return err
		}
		if err == nil {
			owner := metav1.GetControllerOf(&job)
			if owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != stageAccountingKind || owner.Name != scope.Name || owner.UID != scope.UID || e.JobUID != "" && e.JobUID != string(job.UID) {
				return fmt.Errorf("stage outcome endpoint preflight Job identity changed")
			}
			// A repair keeps the previous receipt until the replacement intent is
			// durable. Only the current attempt may reuse its own active slot.
			if !preparingRepairOutcome(scope) || !e.Settled || e.State != stageExecutionCompleted {
				existing = &job
			}
		}
	}
	return r.Deps.EndpointAdmission.CheckProviderCapacity(ctx, scope.Namespace, provider, existing)
}
