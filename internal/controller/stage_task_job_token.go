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
	"bytes"
	"context"
	"encoding/base64"

	"fmt"
	"math"
	"reflect"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/jsquirrelz/tide/pkg/dispatch"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
)

func (r *TaskReconciler) checkStageTaskJobToken(task *tidev1.Task, input *stageadmission.TaskInput, job *batchv1.Job) error {
	if task == nil || input == nil || job == nil {
		return fmt.Errorf("task token validation requires observed owner and input")
	}
	if input.Caps.WallClockSeconds > math.MaxInt32 {
		return fmt.Errorf("task Job runtime exceeds supported bounds")
	}
	expected, err := input.Envelope(task.Status.StageExecution)
	if err != nil {
		return err
	}
	actual, err := stageJobEnvelope(job)
	if err != nil {
		return err
	}
	expected.SignedToken, expected.ProxyEndpoint = actual.SignedToken, credproxyEndpoint
	if !reflect.DeepEqual(expected, *actual) {
		return fmt.Errorf("task Job envelope differs from retained input")
	}
	deadline := int64(input.Caps.WallClockSeconds) + podjob.DefaultWallClockGraceSeconds
	if job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds != deadline {
		return fmt.Errorf("task Job deadline differs from retained input")
	}
	if err := credproxy.VerifyFor(r.Deps.SigningKey, actual.SignedToken, string(task.UID), time.Duration(deadline)*time.Second); err != nil {
		return fmt.Errorf("task Job token lacks authenticated runtime validity: %w", err)
	}
	subagent, err := stageJobContainer(job.Spec.Template.Spec.Containers, podjob.ContainerNameSubagent)
	if err != nil {
		return err
	}
	for name, want := range map[string]string{"ANTHROPIC_API_KEY": actual.SignedToken, "ANTHROPIC_AUTH_TOKEN": actual.SignedToken, "TIDE_TASK_UID": string(task.UID)} {
		got, err := stageJobLiteralEnv(subagent, name)
		if err != nil || got != want {
			return fmt.Errorf("task subagent credential transport mismatch")
		}
	}
	return nil
}

// sealTaskTransport is only for the in-memory, already verified candidate
// at the first creation commit. Never refresh a Job on recovery. The draft
// credential is used to validate the full transport during preflight only.
func sealTaskTransport(key []byte, task *tidev1.Task, job *batchv1.Job) (time.Time, error) {
	var zero time.Time
	in, err := validateCredentialDraft(key, task, job)
	if err != nil {
		return zero, err
	}
	writer, err := podjob.EnvelopeCarrier(&job.Spec.Template.Spec)
	if err != nil {
		return zero, err
	}
	encoded, err := podjob.EnvelopeValue(writer)
	if err != nil {
		return zero, err
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return zero, fmt.Errorf("invalid Task credential transport")
	}
	sub, err := stageJobContainer(job.Spec.Template.Spec.Containers, podjob.ContainerNameSubagent)
	if err != nil {
		return zero, err
	}
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		v, err := stageJobLiteralEnv(sub, name)
		if err != nil || v != in.SignedToken {
			return zero, fmt.Errorf("task credential transport changed")
		}
	}
	old := []byte(`"signedToken":"` + in.SignedToken + `"`)
	if bytes.Count(raw, old) != 1 {
		return zero, fmt.Errorf("ambiguous Task credential transport")
	}
	stamp := time.Now().UTC()
	runtime := time.Duration(*job.Spec.ActiveDeadlineSeconds) * time.Second
	token, err := credproxy.Sign(key, in.TaskUID, runtime+stageJobActivationWindow)
	if err != nil {
		return zero, err
	}
	replacement := []byte(`"signedToken":"` + token + `"`)
	if err := podjob.ReplaceEnvelopeValue(writer, encoded, base64.StdEncoding.EncodeToString(bytes.Replace(raw, old, replacement, 1))); err != nil {
		return zero, err
	}
	for n := range sub.Env {
		if sub.Env[n].Name == "ANTHROPIC_API_KEY" || sub.Env[n].Name == "ANTHROPIC_AUTH_TOKEN" {
			sub.Env[n].Value = token
		}
	}
	after, err := stageJobEnvelope(job)
	in.SignedToken = token
	if err != nil || !reflect.DeepEqual(in, after) {
		return zero, fmt.Errorf("task transport changed while sealing")
	}
	return stamp, credproxy.VerifyFor(key, token, in.TaskUID, runtime)
}

// Call after all live reads, including endpoint capacity and object fences.
func verifyActivationCoverage(key []byte, task *tidev1.Task, job *batchv1.Job, window time.Time) error {
	in, err := stageJobEnvelope(job)
	if err != nil {
		return err
	}
	if in.TaskUID != string(task.UID) || in.AttemptID != job.Name || job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds <= 0 || *job.Spec.ActiveDeadlineSeconds > math.MaxInt32 {
		return fmt.Errorf("task activation identity or deadline changed")
	}
	runtime := time.Duration(*job.Spec.ActiveDeadlineSeconds) * time.Second
	if !window.IsZero() && time.Now().Add(runtime).After(window) {
		return fmt.Errorf("original verification window cannot cover Job")
	}
	return credproxy.VerifyFor(key, in.SignedToken, string(task.UID), runtime)
}

func validateCredentialDraft(key []byte, task *tidev1.Task, job *batchv1.Job) (*dispatch.EnvelopeIn, error) {
	if job == nil || job.UID != "" || job.ResourceVersion != "" || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != "" || task == nil || task.UID == "" || job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds <= 0 || *job.Spec.ActiveDeadlineSeconds > math.MaxInt32 {
		return nil, fmt.Errorf("credential sealing requires a new suspended Task Job")
	}
	in, err := stageJobEnvelope(job)
	if err != nil {
		return nil, err
	}
	e, h := task.Status.StageExecution, task.Status.StageCheckExecution
	executor := in.Role == "executor" && e != nil && e.ID == job.Name && e.JobUID == "" && e.DispatchStartedAt == nil && e.State == stageExecutionRequested
	check := in.Role == "verifier" && h != nil && h.ID == job.Name && h.JobUID == "" && h.DispatchStartedAt == nil && h.State == stageExecutionRequested
	if (!executor && !check) || in.TaskUID != string(task.UID) || in.AttemptID != job.Name || in.Level != "task" {
		return nil, fmt.Errorf("task credential sealing identity changed")
	}
	if err := credproxy.Verify(key, in.SignedToken, in.TaskUID); err != nil {
		return nil, err
	}
	return in, nil
}

func (r *TaskReconciler) sealPreparedTask(ctx context.Context, lease *stageadmission.AdmissionLease, p *tidev1.Project, task *tidev1.Task, job *batchv1.Job) (time.Time, error) {
	if err := stageadmission.FenceAdmissionReads(ctx); err != nil {
		return time.Time{}, err
	}
	if err := lease.CheckProject(ctx, p); err != nil {
		return time.Time{}, err
	}
	return sealTaskTransport(r.Deps.SigningKey, task, job)
}

func (r *TaskReconciler) checkActivation(ctx context.Context, lease *stageadmission.AdmissionLease, p *tidev1.Project, task *tidev1.Task, job *batchv1.Job, checkRepo *gogit.Repository) error {
	var deadline time.Time
	if checkRepo != nil {
		window, err := readStageTaskCheckWindow(ctx, checkRepo, task)
		if err != nil {
			return err
		}
		deadline = window.deadline
	}
	if err := stageadmission.FenceAdmissionReads(ctx); err != nil {
		return err
	}
	if err := lease.CheckProject(ctx, p); err != nil {
		return err
	}
	return verifyActivationCoverage(r.Deps.SigningKey, task, job, deadline)
}
