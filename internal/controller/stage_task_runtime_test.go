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
	"reflect"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestStageTaskRuntimeResolution(t *testing.T) {
	t.Parallel()
	project := &tidev1.Project{}
	task := &tidev1.Task{}
	task.Namespace = "test"
	defaults := ProviderDefaults{Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64), Models: map[string]string{"task": "gpt-5.4-mini"}, PerLevelVendors: map[string]string{"task": "openai"}}
	provider, image, caps, err := resolveStageTaskRuntime(project, task, defaults)
	if err != nil || provider.Vendor != "openai" || provider.Model != "gpt-5.4-mini" || image != defaults.Image || caps.WallClockSeconds != 7200 || caps.FinishSeconds != 0 || caps.Iterations != 300 || caps.InputTokens != defaultInputTokens || caps.OutputTokens != defaultOutputTokens {
		t.Fatalf("bounded runtime defaults differ: %v", err)
	}
	if task.Spec.Caps != nil {
		t.Fatal("resolution changed authored caps")
	}
	task.Spec.Caps = &tidev1.Caps{WallClockSeconds: 300, Iterations: 7, InputTokens: 1000, OutputTokens: 500}
	_, _, caps, err = resolveStageTaskRuntime(project, task, defaults)
	if err != nil || caps.WallClockSeconds != 300 || caps.Iterations != 7 || caps.InputTokens != 1000 || caps.OutputTokens != 500 {
		t.Fatalf("explicit runtime caps not preserved: %v", err)
	}
	// A Project bounds the Tasks that name no limit of their own, each limit by itself.
	project.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Limits: &tidev1.RunLimits{WallClockSeconds: 900, Iterations: 40, FinishSeconds: 90}}
	project.Spec.Subagent.Levels.Stage = &tidev1.LevelConfig{Limits: &tidev1.RunLimits{WallClockSeconds: 1, Iterations: 1, FinishSeconds: 1}}
	for name, tc := range map[string]struct {
		authored *tidev1.Caps
		want     dispatch.Caps
	}{
		"Project limits": {nil, dispatch.Caps{WallClockSeconds: 900, Iterations: 40, FinishSeconds: 90, InputTokens: defaultInputTokens, OutputTokens: defaultOutputTokens}},
		"Task time":      {&tidev1.Caps{WallClockSeconds: 300}, dispatch.Caps{WallClockSeconds: 300, Iterations: 40, FinishSeconds: 90, InputTokens: defaultInputTokens, OutputTokens: defaultOutputTokens}},
		"Task rounds":    {&tidev1.Caps{Iterations: 7}, dispatch.Caps{WallClockSeconds: 900, Iterations: 7, FinishSeconds: 90, InputTokens: defaultInputTokens, OutputTokens: defaultOutputTokens}},
	} {
		limited := task.DeepCopy()
		limited.Spec.Caps = tc.authored
		if _, _, caps, err := resolveStageTaskRuntime(project, limited, defaults); err != nil || caps != tc.want {
			t.Fatal(name, caps, err)
		}
		if !reflect.DeepEqual(limited.Spec.Caps, tc.authored) {
			t.Fatal("resolution changed authored caps")
		}
	}
	project.Spec.Subagent.Levels = tidev1.LevelOverrides{}
	for _, invalid := range []string{"negative caps", "auxiliary", "override", "mutable image", "vendor mismatch"} {
		t.Run(invalid, func(t *testing.T) {
			candidate := task.DeepCopy()
			config := defaults
			switch invalid {
			case "negative caps":
				candidate.Spec.Caps.InputTokens = -1
			case "auxiliary":
				candidate.Spec.Rung = "plan"
			case "override":
				candidate.Spec.DispatchOverride = &tidev1.DispatchOverride{}
			case "mutable image":
				config.Image = "executor:latest"
			case "vendor mismatch":
				config.PerLevelVendors = map[string]string{"task": "anthropic"}
			}
			if _, _, _, err := resolveStageTaskRuntime(project, candidate, config); err == nil {
				t.Fatal("invalid runtime accepted")
			}
		})
	}
}

func TestStageTaskDispatchOverride(t *testing.T) {
	t.Parallel()
	defaults := ProviderDefaults{Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64), Models: map[string]string{"task": "gpt-5.4-mini"}, PerLevelVendors: map[string]string{"task": "openai"}}
	overrideImage := "example.invalid/alternate@sha256:" + strings.Repeat("b", 64)
	for _, tc := range []struct {
		name                 string
		override             tidev1.DispatchOverride
		vendor, model, image string
	}{
		{"model", tidev1.DispatchOverride{Model: "alternate"}, "openai", "alternate", defaults.Image},
		{"image", tidev1.DispatchOverride{Image: overrideImage}, "openai", "gpt-5.4-mini", overrideImage},
		{"provider", tidev1.DispatchOverride{Vendor: "anthropic", Model: "claude-test"}, "anthropic", "claude-test", defaults.Image},
		{"mutable", tidev1.DispatchOverride{Image: "worker:latest"}, "", "", ""},
		{"inconsistent vendor", tidev1.DispatchOverride{Vendor: "anthropic"}, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &tidev1.Task{Spec: tidev1.TaskSpec{DispatchOverride: &tc.override}}
			task.Namespace = "test"
			provider, image, _, err := resolveStageTaskRuntime(&tidev1.Project{}, task, defaults)
			if tc.vendor == "" {
				if err == nil {
					t.Fatal("accepted invalid override")
				}
				return
			}
			if err != nil || provider.Vendor != tc.vendor || provider.Model != tc.model || image != tc.image {
				t.Fatalf("override failed: %+v %s %v", provider, image, err)
			}
		})
	}
}
