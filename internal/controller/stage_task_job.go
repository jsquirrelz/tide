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

// buildStageTaskJob constructs suspended transport from a retained input and
// protected reservation. It performs no API writes. The caller still owns the
// Project Lease, credential/PVC provenance, all admission gates and Job binding.
func (r *TaskReconciler) buildStageTaskJob(task *tidev1.Task, project *tidev1.Project, input *stageadmission.TaskInput, secretUID, pvc string) (*batchv1.Job, error) {
	if err := r.checkStageTaskJobInputs(task, project, input, secretUID, pvc); err != nil {
		return nil, err
	}
	token, err := credproxy.Sign(r.Deps.SigningKey, string(task.UID), time.Duration(input.Caps.WallClockSeconds+int(podjob.DefaultWallClockGraceSeconds))*time.Second+stageJobActivationWindow)
	if err != nil {
		return nil, err
	}
	return r.stageTaskJobWithToken(task, project, input, secretUID, pvc, token)
}

// Retained-Job comparison must reconstruct with its original token, never renew it.
func (r *TaskReconciler) stageTaskJobWithToken(task *tidev1.Task, project *tidev1.Project, input *stageadmission.TaskInput, secretUID, pvc, token string) (*batchv1.Job, error) {
	if err := r.checkStageTaskJobInputs(task, project, input, secretUID, pvc); err != nil {
		return nil, err
	}
	e := task.Status.StageExecution
	envelope, err := input.Envelope(e)
	if err != nil {
		return nil, err
	}
	envelope.SignedToken, envelope.ProxyEndpoint = token, credproxyEndpoint
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	// The shared executor builder takes caps from TaskSpec. Use an owned copy
	// with the already-resolved snapshot caps; never rewrite the authored Task.
	transport := task.DeepCopy()
	transport.Spec.Caps = &tidev1.Caps{WallClockSeconds: int32(input.Caps.WallClockSeconds), Iterations: int32(input.Caps.Iterations), InputTokens: input.Caps.InputTokens, OutputTokens: input.Caps.OutputTokens}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{
		Kind: podjob.JobKindExecutor, Task: transport, ParentObj: transport, Level: "task", Project: project,
		ProjectUID: string(project.UID), Attempt: int(e.Attempt), SignedToken: token,
		EnvelopeInJSON: raw, SubagentImage: input.Image, CredproxyImage: r.Deps.CredproxyImage,
		SecretUID: secretUID, PVCName: pvc, EstimatedCostCents: e.Reservation.Cents,
		AgentName: name, AgentEmail: email,
		WorktreeCheckoutImage: r.Deps.TidePushImage, WorktreeBranch: input.StartCommit(),
		PricingOverridesJSON: r.Deps.PricingOverridesJSON, EgressProxyEndpoint: r.Deps.EgressProxyEndpoint,
	})
	if err != nil {
		return nil, err
	}
	if err := configureStageChat(job, &envelope, r.Deps.StageExecutorRequestBytes); err != nil {
		return nil, err
	}
	setStageJobDefaults(job)
	if job.Labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(e.Reservation.Cents, 10) {
		return nil, fmt.Errorf("task endpoint estimate exceeds the durable reservation")
	}
	if err := owner.EnsureOwnerRef(job, task, r.Scheme); err != nil {
		return nil, err
	}
	if err := r.checkStageTaskJobToken(task, input, job); err != nil {
		return nil, err
	}
	return job, nil
}

func (r *TaskReconciler) checkStageTaskJobInputs(task *tidev1.Task, project *tidev1.Project, input *stageadmission.TaskInput, secretUID, pvc string) error {
	if task == nil || project == nil || input == nil || r.Scheme == nil || secretUID == "" || pvc == "" || r.Deps.CredproxyImage == "" || r.Deps.TidePushImage == "" {
		return fmt.Errorf("task Job requires observed input and runtime configuration")
	}
	if !task.DeletionTimestamp.IsZero() || !project.DeletionTimestamp.IsZero() || task.Namespace != project.Namespace || task.Spec.ProjectRef == nil || *task.Spec.ProjectRef != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) || project.Spec.TopologyMode != tidev1.TopologyModeStages || !slices.Contains(task.Finalizers, budget.StageTaskAccountingFinalizer) || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) {
		return fmt.Errorf("task Job requires active accounting protection and original Project")
	}
	return checkStageTaskJobSnapshot(task, project, input)
}

func checkStageTaskJobSnapshot(task *tidev1.Task, project *tidev1.Project, input *stageadmission.TaskInput) error {
	e := task.Status.StageExecution
	if e == nil || e.Reservation == nil || e.Reservation.Cents < 1 || e.State != stageExecutionRequested || e.Settled || e.JobUID != "" || input.Task.Name != task.Name || input.Task.UID != string(task.UID) || input.Namespace != task.Namespace || !apiequality.Semantic.DeepEqual(input.Spec, task.Spec) {
		return fmt.Errorf("task Job does not match a reserved prepared input")
	}
	if input.Caps.WallClockSeconds > math.MaxInt32 || input.Caps.Iterations > math.MaxInt32 {
		return fmt.Errorf("task Job caps exceed supported runtime bounds")
	}
	if project.Spec.MCP != nil || project.Spec.Memory != nil && project.Spec.Memory.Mode != stageMemoryDisabled {
		return fmt.Errorf("task Job MCP and memory authority remain unqualified")
	}
	return nil
}
