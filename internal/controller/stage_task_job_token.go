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
	"fmt"
	"math"
	"reflect"
	"time"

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
