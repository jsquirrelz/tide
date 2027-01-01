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
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

// stageJobActivationWindow permits bounded suspended creation/binding recovery.
// Expiry is never extended by retrying an existing Job.
const stageJobActivationWindow = stageadmission.TaskActivationWindow
const stageMemoryDisabled = "off"

// buildStagePlannerJob constructs the immutable attempt transport. The caller
// must read the credential Secret UID, hold admission authority and repeat its
// checks before publishing dispatch-start and creating the Job. Construction
// neither persists dispatch authority nor consumes a budget bypass.
func (r *StageReconciler) buildStagePlannerJob(scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, secretUID, pvc string) (*batchv1.Job, error) {
	if err := r.checkStageJobInputs(scope, project, input, secretUID, pvc); err != nil {
		return nil, err
	}
	token, err := credproxy.Sign(r.Deps.SigningKey, string(scope.UID), time.Duration(input.Caps.WallClockSeconds+int(podjob.DefaultWallClockGraceSeconds))*time.Second+stageJobActivationWindow)
	if err != nil {
		return nil, err
	}
	return r.stagePlannerJobWithToken(scope, project, input, secretUID, pvc, token)
}

// Reconstructing expected transport must reuse the retained token exactly.
func (r *StageReconciler) stagePlannerJobWithToken(scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, secretUID, pvc, token string) (*batchv1.Job, error) {
	if err := r.checkStageJobInputs(scope, project, input, secretUID, pvc); err != nil {
		return nil, err
	}
	execution := scope.Status.PlannerExecution
	envelope, err := input.Envelope(execution)
	if err != nil {
		return nil, err
	}
	envelope.SignedToken = token
	envelope.ProxyEndpoint = credproxyEndpoint
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{
		Kind: podjob.JobKindPlanner, ParentObj: scope, Level: stagePlannerLevel, Project: project,
		ProjectUID: string(project.UID), Attempt: int(execution.Attempt), SignedToken: token,
		EnvelopeInJSON: raw, SubagentImage: input.Image, CredproxyImage: r.Deps.CredproxyImage,
		SecretUID: secretUID, PVCName: pvc, EstimatedCostCents: execution.Reservation.Cents,
		Caps:      &tidev1.Caps{WallClockSeconds: int32(input.Caps.WallClockSeconds), Iterations: int32(input.Caps.Iterations), InputTokens: input.Caps.InputTokens, OutputTokens: input.Caps.OutputTokens},
		AgentName: name, AgentEmail: email, ReadOnly: true, EnvelopeSeatSuffix: "-" + execution.ID,
		WorktreeCheckoutImage: r.Deps.TidePushImage, WorktreeBranch: input.BaseCommit,
		PricingOverridesJSON: r.Deps.PricingOverridesJSON, EgressProxyEndpoint: r.Deps.EgressProxyEndpoint,
	})
	if err != nil {
		return nil, err
	}
	if err := configureStageChat(job, &envelope, r.Deps.StagePlannerRequestBytes); err != nil {
		return nil, err
	}
	// Stage attempts derive their identity from the full immutable input, not
	// only the owner UID and attempt counter used by legacy planners.
	job.Name = execution.JobName
	job.Spec.Suspend = new(true)
	setStageJobDefaults(job)
	if job.Labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(execution.Reservation.Cents, 10) {
		return nil, fmt.Errorf("stage endpoint estimate exceeds the durable reservation")
	}
	if err := owner.EnsureOwnerRef(job, scope, r.Scheme); err != nil {
		return nil, err
	}
	if err := r.checkStagePlannerJobToken(scope, input, job); err != nil {
		return nil, err
	}
	return job, nil
}

func (r *StageReconciler) checkStageJobInputs(scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, secretUID, pvc string) error {
	if scope == nil || project == nil || input == nil || r.Scheme == nil || secretUID == "" || pvc == "" || r.Deps.CredproxyImage == "" || r.Deps.TidePushImage == "" {
		return fmt.Errorf("stage Job requires observed inputs and runtime configuration")
	}
	return checkStageJobIdentity(scope, project, input)
}

func checkStageJobIdentity(scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput) error {
	if !scope.DeletionTimestamp.IsZero() || !project.DeletionTimestamp.IsZero() || scope.Namespace != project.Namespace || scope.Spec.ProjectRef != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) || project.Spec.TopologyMode != tidev1.TopologyModeStages || !slices.Contains(scope.Finalizers, budget.StageAccountingFinalizer) || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) {
		return fmt.Errorf("stage Job requires active accounting protection and original Project")
	}
	e := scope.Status.PlannerExecution
	if e == nil || e.Reservation == nil || e.Reservation.Cents < 1 || e.State != stageExecutionRequested || e.Settled || e.JobUID != "" || input.Stage.Name != scope.Name || input.Stage.UID != string(scope.UID) || input.Namespace != scope.Namespace || input.Scope.ProjectRef != scope.Spec.ProjectRef {
		return fmt.Errorf("stage Job does not match a reserved prepared execution")
	}
	if input.Caps.WallClockSeconds > math.MaxInt32 || input.Caps.Iterations > math.MaxInt32 {
		return fmt.Errorf("stage Job caps exceed supported runtime bounds")
	}
	if project.Spec.MCP != nil || project.Spec.Memory != nil && project.Spec.Memory.Mode != stageMemoryDisabled {
		return fmt.Errorf("stage Job MCP and memory authority remain unqualified")
	}
	return nil
}

// Reviewer seats share the planning transport. Only the corresponding role's
// endpoint sidecar receives a bound, never the worker or an independent review.
func configureStageChat(job *batchv1.Job, envelope *dispatch.EnvelopeIn, limits map[string]int) error {
	n, enabled := limits[envelope.Provider.EndpointRef]
	if !enabled {
		return nil
	}
	var key string
	switch envelope.Role {
	case "planner":
		key = credproxy.PlannerRequestBytesEnv
	case "executor":
		key = credproxy.ExecutorRequestBytesEnv
	default:
		return nil
	}
	value := strconv.Itoa(n)
	if _, err := credproxy.ChatRequestLimit(value, envelope.Provider.Endpoint); err != nil {
		return err
	}
	containers := job.Spec.Template.Spec.InitContainers
	index := slices.IndexFunc(containers, func(c corev1.Container) bool { return c.Name == podjob.ContainerNameCredproxy })
	if index < 0 {
		return fmt.Errorf("chat request budget requires the endpoint proxy")
	}
	containers[index].Env = append(containers[index].Env, corev1.EnvVar{Name: key, Value: value})
	return nil
}
