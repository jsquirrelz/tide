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

package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

//go:embed stage_check_seed.py
var stageCheckSeed string

//go:embed stage_check_capture.py
var stageCheckScript string

func stageCheckSetup(image string) ([]any, error) {
	certificate, key, err := cert()
	if err != nil {
		return nil, err
	}
	return render(setupTemplate, map[string]string{"Image": image, "Certificate": certificate, "Key": key,
		"Server": serverScript, "Seed": stageCheckSeed})
}

func stageCheckJobs(image, proxy, checkout, inputPath string, negative bool) ([]any, error) {
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, err
	}
	var check dispatch.StageTaskCheckContext
	if err := json.Unmarshal(raw, &check); err != nil {
		return nil, err
	}
	if check.Version != 1 {
		return nil, fmt.Errorf("invalid fixture check context")
	}
	if negative {
		check.ID = "tide-stage-check-" + strings.Repeat("d", 40)
		check.IntegrationGate = new("exit 7")
	}
	inputRate, outputRate := int64(20), int64(40)
	endpoint := dispatch.InferenceEndpoint{Name: "fixture", Namespaces: []string{namespace},
		Protocol: dispatch.ProtocolOpenAIChat, BaseURL: "https://inference.test.svc/api/v1", Model: "fixture-coder",
		Revision: "fixture-r1", SecretName: "inference-key", SecretKey: "api-key", CASecretName: "inference-tls",
		MaxConcurrent: 3, ReserveCents: 10, UsageMode: "fixed",
		InputCentsPerMillion: &inputRate, OutputCentsPerMillion: &outputRate}.WithDigest()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "fixture", Namespace: namespace, UID: projectUID}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{
		Name: "fixture-stage-task", Namespace: namespace, UID: "fixture-stage-task"}}
	task.Spec.StageRef = &tidev1.TaskStageRef{Name: "synthetic-parent", UID: "synthetic-stage",
		Revision: 1, PlanDigest: strings.Repeat("d", 64), ChildKey: "work"}
	now := metav1.Now()
	task.Status.StageExecution = &tidev1.StageTaskExecution{ID: check.ExecutorID, JobName: check.ExecutorID,
		OwnerUID: string(task.UID), Parent: *task.Spec.StageRef, Attempt: 1, JobUID: check.ExecutorJobUID,
		Input: tidev1.StageArtifactRef{SHA256: check.InputDigest}, State: "Completed", Settled: true,
		SettledCostCents: new(int64(37)), DispatchStartedAt: &now, Output: &tidev1.StageArtifactRef{}}
	token, err := credproxy.Sign([]byte(signingKey), string(task.UID), 15*time.Minute)
	if err != nil {
		return nil, err
	}
	in := dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn,
		TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: check.ID, Role: "verifier", Level: "task",
		Prompt: "Verify the exact integrated output using the declared checks", SignedToken: token,
		Provider: dispatch.ProviderSpec{Vendor: endpoint.Vendor(), Model: endpoint.Model,
			EndpointRef: endpoint.Name, Endpoint: &endpoint},
		StageTaskCheck: &check, Verify: &dispatch.VerifyContext{
			Commands: []string{"test -f result.txt"}, RequiredArtifacts: []string{"result.txt"}}}
	envelope, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{Kind: podjob.JobKindVerifier,
		Task: task, ParentObj: task, Level: "task", Project: project, ProjectUID: projectUID, Attempt: 1,
		SignedToken: token, EnvelopeInJSON: envelope, SubagentImage: image, CredproxyImage: proxy,
		PVCName: "tide-projects", ReadOnly: true, AgentName: "Fixture", AgentEmail: "fixture@example.invalid",
		EstimatedCostCents: endpoint.ReserveCents, StageTaskCheck: &check,
		WorktreeCheckoutImage: checkout, WorktreeBranch: check.BaseCommit})
	if err != nil {
		return nil, err
	}
	job.TypeMeta = metav1.TypeMeta{APIVersion: batchv1.SchemeGroupVersion.String(), Kind: "Job"}
	job.Spec.BackoffLimit = new(int32(0))
	for i := range job.Spec.Template.Spec.Containers {
		job.Spec.Template.Spec.Containers[i].ImagePullPolicy = corev1.PullNever
	}
	return []any{job}, nil
}
