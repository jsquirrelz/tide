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
	"encoding/hex"
	"fmt"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// resolveStageTaskRuntime applies existing provider/image precedence and finite
// defaults without modifying authored Task caps or consulting retained input.
func resolveStageTaskRuntime(project *tidev1.Project, task *tidev1.Task, defaults ProviderDefaults) (dispatch.ProviderSpec, string, dispatch.Caps, error) {
	empty := dispatch.ProviderSpec{}
	if project == nil || task == nil || task.Spec.Tidepool != nil || task.Spec.DispatchOverride != nil && *task.Spec.DispatchOverride == (tidev1.DispatchOverride{}) || task.Spec.Rung != "" && task.Spec.Rung != "task" {
		return empty, "", dispatch.Caps{}, fmt.Errorf("stage Task runtime requires a supported executor shape")
	}
	if _, err := defaults.WorkerEnvironments.verifier(project, task, ""); err != nil {
		return empty, "", dispatch.Caps{}, err
	}
	provider := resolveTaskProvider(project, task, defaults)
	if override := task.Spec.DispatchOverride; (override == nil || override.Model == "") && !vendorOverrideModelSatisfied(project, "task", provider.Vendor, defaults) {
		return empty, "", dispatch.Caps{}, fmt.Errorf("stage Task vendor requires a matching explicit model")
	}
	if err := stageadmission.ValidateProvider(task.Namespace, provider); err != nil {
		return empty, "", dispatch.Caps{}, err
	}
	image := resolveTaskImage(project, task, defaults)
	name, digest, found := strings.Cut(image, "@sha256:")
	_, digestErr := hex.DecodeString(digest)
	if !found || name == "" || len(name) > 512 || strings.ContainsAny(name, " \t\r\n") || len(digest) != 64 || strings.ToLower(digest) != digest || digestErr != nil {
		return empty, "", dispatch.Caps{}, fmt.Errorf("stage Task runtime requires a digest-pinned image")
	}
	limits := runLimits(project, "task")
	authored := tidev1.Caps{}
	if task.Spec.Caps != nil {
		authored = *task.Spec.Caps
	}
	if authored.WallClockSeconds == 0 {
		authored.WallClockSeconds = limits.WallClockSeconds
	}
	if authored.Iterations == 0 {
		authored.Iterations = limits.Iterations
	}
	caps, err := resolveStageTaskCaps(&authored, defaultExecutorIterations)
	caps.FinishSeconds = int(limits.FinishSeconds)
	return provider, image, caps, err
}

func resolveStageTaskCaps(authored *tidev1.Caps, iterations int) (dispatch.Caps, error) {
	if authored != nil && (authored.WallClockSeconds < 0 || authored.Iterations < 0 || authored.InputTokens < 0 || authored.OutputTokens < 0) {
		return dispatch.Caps{}, fmt.Errorf("stage Task runtime caps must not be negative")
	}
	resolved := podjob.DefaultCaps(authored, podjob.JobKindExecutor)
	caps := dispatch.Caps{WallClockSeconds: int(resolved.WallClockSeconds), Iterations: int(resolved.Iterations), InputTokens: resolved.InputTokens, OutputTokens: resolved.OutputTokens}
	if caps.Iterations == 0 {
		caps.Iterations = iterations
	}
	if caps.InputTokens == 0 {
		caps.InputTokens = defaultInputTokens
	}
	if caps.OutputTokens == 0 {
		caps.OutputTokens = defaultOutputTokens
	}
	return caps, nil
}
