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
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
)

// buildStageOutcomeJob constructs suspended transport from a retained input and
// protected reservation. It performs no API writes. The caller still owns the
// Project Lease, credential/PVC provenance, all admission gates and Job binding.
func (r *StageReconciler) buildStageOutcomeJob(scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.OutcomeCheckInput, secretUID, pvc string) (*batchv1.Job, error) {
	if err := r.checkStageOutcomeJobInputs(scope, project, input, secretUID, pvc); err != nil {
		return nil, err
	}
	token, err := credproxy.Sign(r.Deps.SigningKey, string(scope.UID), time.Duration(input.Caps.WallClockSeconds+int(podjob.DefaultWallClockGraceSeconds))*time.Second+stageJobActivationWindow)
	if err != nil {
		return nil, err
	}
	return r.stageOutcomeJobWithToken(scope, project, input, secretUID, pvc, token)
}

// Retained-Job comparison must reconstruct with its original token, never renew it.
func (r *StageReconciler) stageOutcomeJobWithToken(scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.OutcomeCheckInput, secretUID, pvc, token string) (*batchv1.Job, error) {
	if err := r.checkStageOutcomeJobInputs(scope, project, input, secretUID, pvc); err != nil {
		return nil, err
	}
	e := scope.Status.VerificationExecution
	envelope, err := input.Envelope(e)
	if err != nil {
		return nil, err
	}
	envelope.SignedToken, envelope.ProxyEndpoint = token, credproxyEndpoint
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	// Render an owned Stage and explicit verifier caps without a Task surrogate.
	transport := scope.DeepCopy()
	caps := &tidev1.Caps{WallClockSeconds: int32(input.Caps.WallClockSeconds), Iterations: int32(input.Caps.Iterations), InputTokens: input.Caps.InputTokens, OutputTokens: input.Caps.OutputTokens}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{
		Kind: podjob.JobKindVerifier, ParentObj: transport, Level: "stage", Project: project, Caps: caps,
		ReadOnly: true, StageOutcomeCheck: envelope.StageOutcomeCheck, GateCommand: envelope.Verify.GateCommand,
		ProjectUID: string(project.UID), Attempt: int(e.Attempt), SignedToken: token,
		EnvelopeInJSON: raw, SubagentImage: input.Image, CredproxyImage: r.Deps.CredproxyImage,
		SecretUID: secretUID, PVCName: pvc, EstimatedCostCents: e.Reservation.Cents,
		AgentName: name, AgentEmail: email,
		WorktreeCheckoutImage: r.Deps.TidePushImage, WorktreeBranch: input.Subject.BaseCommit,
		PricingOverridesJSON: r.Deps.PricingOverridesJSON, EgressProxyEndpoint: r.Deps.EgressProxyEndpoint,
	})
	if err != nil {
		return nil, err
	}
	setStageJobDefaults(job)
	if job.Labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(e.Reservation.Cents, 10) {
		return nil, fmt.Errorf("stage outcome endpoint estimate exceeds the durable reservation")
	}
	if err := owner.EnsureOwnerRef(job, scope, r.Scheme); err != nil {
		return nil, err
	}
	if err := r.checkStageOutcomeJobToken(scope, input, job); err != nil {
		return nil, err
	}
	return job, nil
}

func (r *StageReconciler) checkStageOutcomeJobInputs(scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.OutcomeCheckInput, secretUID, pvc string) error {
	if scope == nil || project == nil || input == nil || input.Subject == nil || r.Scheme == nil || secretUID == "" || pvc == "" || r.Deps.CredproxyImage == "" || r.Deps.TidePushImage == "" {
		return fmt.Errorf("stage outcome Job requires observed input and runtime configuration")
	}
	if !scope.DeletionTimestamp.IsZero() || !project.DeletionTimestamp.IsZero() || scope.Namespace != project.Namespace || scope.Spec.ProjectRef != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) || project.Spec.TopologyMode != tidev1.TopologyModeStages || !slices.Contains(scope.Finalizers, budget.StageAccountingFinalizer) || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) {
		return fmt.Errorf("stage outcome Job requires active accounting protection and original Project")
	}
	return checkStageOutcomeJobSnapshot(scope, project, input)
}

func checkStageOutcomeJobSnapshot(scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.OutcomeCheckInput) error {
	e := scope.Status.VerificationExecution
	if e == nil || e.Reservation == nil || e.Reservation.Cents < 1 || e.State != stageExecutionRequested || e.Settled || e.JobUID != "" || input.Subject.Stage != (tidev1.ScopeRef{Kind: stageKind, Name: scope.Name, UID: string(scope.UID)}) || input.Subject.Namespace != scope.Namespace {
		return fmt.Errorf("stage outcome Job does not match a reserved prepared input")
	}
	spec := scope.DeepCopy().Spec
	snapshot := stageadmission.PlannerScopeInput{ProjectRef: spec.ProjectRef, ParentRef: spec.ParentRef, ParentAdmission: spec.ParentAdmission, Goal: spec.Goal, ContextRefs: spec.ContextRefs, PlanningPrerequisites: spec.PlanningPrerequisites, ExecutionDependencies: spec.ExecutionDependencies, PriorPlan: spec.Plan, Budget: spec.Budget, Concurrency: spec.Concurrency}
	if !apiequality.Semantic.DeepEqual(snapshot, input.Subject.Scope) || !apiequality.Semantic.DeepEqual(scope.Status.AdmittedRevision, &input.Subject.Admission) {
		return fmt.Errorf("stage outcome Job current scope differs from retained input")
	}
	if input.Caps.WallClockSeconds > math.MaxInt32 || input.Caps.Iterations > math.MaxInt32 {
		return fmt.Errorf("stage outcome Job caps exceed supported runtime bounds")
	}
	if project.Spec.MCP != nil || project.Spec.Memory != nil && project.Spec.Memory.Mode != stageMemoryDisabled {
		return fmt.Errorf("stage outcome Job MCP and memory authority remain unqualified")
	}
	return nil
}
