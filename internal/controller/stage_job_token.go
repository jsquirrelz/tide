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
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

// checkStagePlannerJobToken validates retained transport, including enough
// remaining token validity for the full Job deadline. Production binding and
// activation checks must call this against the actual Job and verified input.
// It never renews a token; stale suspended attempts require terminal recovery.
// Secret identity, complete Pod contents and all admission checks are separate.
func (r *StageReconciler) checkStagePlannerJobToken(scope *tidev1.Stage, input *stageadmission.PlannerInput, job *batchv1.Job) error {
	if scope == nil || input == nil || job == nil || scope.Status.PlannerExecution == nil || scope.UID == "" || input.Stage.UID != string(scope.UID) {
		return fmt.Errorf("stage token validation requires observed owner and input")
	}
	if input.Caps.WallClockSeconds > math.MaxInt32 {
		return fmt.Errorf("stage Job runtime exceeds supported bounds")
	}
	expected, err := input.Envelope(scope.Status.PlannerExecution)
	if err != nil {
		return err
	}
	envelope, err := stageJobEnvelope(job)
	if err != nil {
		return err
	}
	expected.SignedToken = envelope.SignedToken
	expected.ProxyEndpoint = credproxyEndpoint
	if !reflect.DeepEqual(expected, *envelope) {
		return fmt.Errorf("stage Job envelope differs from retained input")
	}
	deadline := int64(input.Caps.WallClockSeconds) + podjob.DefaultWallClockGraceSeconds
	if job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds != deadline {
		return fmt.Errorf("stage Job deadline differs from retained input")
	}
	if err := credproxy.VerifyFor(r.Deps.SigningKey, envelope.SignedToken, string(scope.UID), time.Duration(deadline)*time.Second); err != nil {
		return fmt.Errorf("stage Job token lacks authenticated runtime validity: %w", err)
	}
	subagent, err := stageJobContainer(job.Spec.Template.Spec.Containers, podjob.ContainerNameSubagent)
	if err != nil {
		return err
	}
	for name, want := range map[string]string{"ANTHROPIC_API_KEY": envelope.SignedToken, "ANTHROPIC_AUTH_TOKEN": envelope.SignedToken, "TIDE_TASK_UID": string(scope.UID)} {
		got, err := stageJobLiteralEnv(subagent, name)
		if err != nil || got != want {
			return fmt.Errorf("stage subagent credential transport mismatch")
		}
	}
	return nil
}

func stageJobEnvelope(job *batchv1.Job) (*dispatch.EnvelopeIn, error) {
	writer, err := stageJobContainer(job.Spec.Template.Spec.InitContainers, podjob.ContainerNameEnvelopeWriter)
	if err != nil {
		return nil, err
	}
	value, err := stageJobLiteralEnv(writer, "ENVELOPE_IN_B64")
	if err != nil {
		return nil, err
	}
	if len(value) > 1024*1024 {
		return nil, fmt.Errorf("stage Job envelope exceeds transport bound")
	}
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("stage Job envelope encoding is invalid")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var envelope dispatch.EnvelopeIn
	if err := decoder.Decode(&envelope); err != nil {
		return nil, fmt.Errorf("stage Job envelope is invalid")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return nil, fmt.Errorf("stage Job envelope has trailing data")
	}
	return &envelope, nil
}

func stageJobContainer(containers []corev1.Container, name string) (*corev1.Container, error) {
	var found *corev1.Container
	for i := range containers {
		if containers[i].Name == name {
			if found != nil {
				return nil, fmt.Errorf("stage Job has duplicate transport container")
			}
			found = &containers[i]
		}
	}
	if found == nil {
		return nil, fmt.Errorf("stage Job transport container is absent")
	}
	return found, nil
}

func stageJobLiteralEnv(container *corev1.Container, name string) (string, error) {
	found := false
	value := ""
	for _, env := range container.Env {
		if env.Name != name {
			continue
		}
		if found || env.ValueFrom != nil {
			return "", fmt.Errorf("stage Job transport value is ambiguous")
		}
		found = true
		value = env.Value
	}
	if !found || value == "" {
		return "", fmt.Errorf("stage Job transport value is absent")
	}
	return value, nil
}
