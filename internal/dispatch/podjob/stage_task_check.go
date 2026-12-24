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

package podjob

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"

	"github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	corev1 "k8s.io/api/core/v1"
)

var stageTaskCheckTransportName = regexp.MustCompile(`^tide-stage-check-[a-f0-9]{40}$`)
var stageTaskCheckTransportDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

// This validates transport, not live dispatch authority or the retained check
// receipt. Production callers still require their original Lease, check input,
// reservation and activation fences, independently of the executor receipt.
func validateStageTaskCheckTransport(opts BuildOptions) error {
	check := opts.StageTaskCheck
	if opts.Kind != JobKindVerifier || opts.Task == nil || opts.Task.Spec.StageRef == nil || opts.Task.Status.StageExecution == nil {
		return fmt.Errorf("stage Task check transport requires a Stage Task verifier")
	}
	if err := validateStageTaskCheckSubject(opts); err != nil {
		return err
	}
	if check.Version != 1 || !stageTaskCheckTransportName.MatchString(check.ID) || !stageTaskTransportName.MatchString(check.ExecutorID) || !stageTaskCheckTransportDigest.MatchString(check.InputDigest) || opts.Attempt < 1 || !opts.ReadOnly || opts.EnvelopeSeatSuffix != "" || opts.Level != "task" || opts.WorktreeCheckoutImage == "" || opts.WorktreeBranch != check.BaseCommit || !stageTaskTransportCommit.MatchString(check.BaseCommit) || !stageTaskTransportCommit.MatchString(check.CandidateCommit) || opts.EstimatedCostCents <= 0 {
		return fmt.Errorf("stage Task check transport requires a reserved pinned independent checkout")
	}
	return validateStageTaskCheckEnvelope(opts)
}

func validateStageTaskCheckSubject(opts BuildOptions) error {
	check := opts.StageTaskCheck
	e := opts.Task.Status.StageExecution
	if opts.Task.Spec.PlanRef != "" || e.OwnerUID != string(opts.Task.UID) || e.Parent != *opts.Task.Spec.StageRef || e.ID != check.ExecutorID || e.JobName != e.ID || e.JobUID == "" || e.JobUID != check.ExecutorJobUID || e.Input.SHA256 != check.InputDigest ||
		e.State != "Completed" || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents < 0 || e.Output == nil || e.DispatchStartedAt == nil {
		return fmt.Errorf("stage Task check transport requires its exact settled executor")
	}
	if opts.ParentObj == nil || opts.ParentObj.GetUID() != opts.Task.UID || opts.ParentObj.GetName() != opts.Task.Name || opts.ParentObj.GetNamespace() != opts.Task.Namespace {
		return fmt.Errorf("stage Task check transport parent differs from Task")
	}
	return nil
}

func validateStageTaskCheckEnvelope(opts BuildOptions) error {
	check := opts.StageTaskCheck
	var in dispatch.EnvelopeIn
	if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
		return err
	}
	if in.APIVersion != dispatch.APIVersionV1Alpha1 || in.Kind != dispatch.KindTaskEnvelopeIn || in.TaskUID != string(opts.Task.UID) || in.LoopRunID != string(opts.Task.UID) || in.AttemptID != check.ID || in.Role != "verifier" || in.Level != "task" || in.Rung != "" || in.Prompt == "" || in.PromptPath != "" || in.SignedToken != opts.SignedToken || !reflect.DeepEqual(in.StageTaskCheck, check) || in.Verify == nil || len(in.Verify.Commands) == 0 || len(in.Verify.Commands) > 17 || len(in.Verify.RequiredArtifacts) > 64 || in.Verify.GateCommand != opts.GateCommand {
		return fmt.Errorf("stage Task check envelope does not bind independent transport")
	}
	return nil
}

func buildStageTaskCheckJobEnv(opts BuildOptions) []corev1.EnvVar {
	if opts.StageTaskCheck == nil && opts.StageOutcomeCheck == nil {
		return nil
	}
	return []corev1.EnvVar{{Name: "TIDE_CHECK_JOB_UID", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{
		APIVersion: "v1", FieldPath: "metadata.labels['batch.kubernetes.io/controller-uid']",
	}}}}
}

func buildStageTaskCheckAgentEnv(opts BuildOptions) []corev1.EnvVar {
	if opts.StageTaskCheck == nil {
		return nil
	}
	return []corev1.EnvVar{
		{Name: pkggit.EnvAgentName, Value: opts.AgentName},
		{Name: pkggit.EnvAgentEmail, Value: opts.AgentEmail},
	}
}
